package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = (*lagResource)(nil)
	_ resource.ResourceWithImportState = (*lagResource)(nil)
)

type lagResource struct {
	cfg *Config
}

type lagModel struct {
	ID    types.String `tfsdk:"id"`
	Name  types.String `tfsdk:"name"`
	Type  types.String `tfsdk:"type"`
	LAGID types.Int64  `tfsdk:"lag_id"`
	Ports types.Set    `tfsdk:"ports"`
}

// NewLAGResource returns the fastiron_lag resource.
func NewLAGResource() resource.Resource {
	return &lagResource{}
}

func (r *lagResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lag"
}

func (r *lagResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a link aggregation group (`lag NAME static|dynamic id N`), FastIron's trunk. " +
			"Adding ports deploys the LAG; the switch then moves the ports' VLAN membership to the LAG, " +
			"so they leave `fastiron_vlan`'s port sets and the LAG appears in its `tagged_lags`/`untagged_lags`. " +
			"Member ports must have the same VLAN membership when they join. " +
			"**A port that leaves the LAG, including when the LAG is destroyed, is disabled by the switch** to avoid a loop; " +
			"the provider leaves it disabled and warns. Re-enable it deliberately, with `fastiron_interface` or by hand. " +
			"Changing the name, type or id replaces the LAG.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The LAG name.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The LAG name: 1 to 64 letters, digits, `_`, `.` or `-`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(client.LAGNameRe, "must be 1 to 64 letters, digits, '_', '.' or '-'"),
				},
			},
			"type": schema.StringAttribute{
				Required:    true,
				Description: "`dynamic` (LACP) or `static`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(client.LAGTypes...),
				},
			},
			"lag_id": schema.Int64Attribute{
				Required:    true,
				Description: "The LAG id, which `fastiron_vlan` refers to (`lag N`). The switch says which ids it takes.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"ports": portSetAttribute("The member ports, as `unit/slot/port`. Empty leaves the LAG un-deployed."),
		},
	}
}

func (r *lagResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

// ImportState takes the LAG name as the id.
func (r *lagResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !client.LAGNameRe.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("%q is not a LAG name this provider manages", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}

func readLAGs(ctx context.Context, cl *session) (map[string]client.LAGConfig, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return nil, err
	}
	if !client.ConfigComplete(output) {
		return nil, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	return client.ParseRunningConfigLAGs(output)
}

// warnDisabled reports the ports the switch disabled when they left the
// LAG.
func warnDisabled(diags *diag.Diagnostics, name string, ports []string) {
	if len(ports) == 0 {
		return
	}
	diags.AddWarning("Ports disabled by the switch",
		fmt.Sprintf("The switch disabled %s when they left LAG %s, to avoid a loop. They stay disabled: "+
			"re-enable them when it is safe, with fastiron_interface (enabled = true) or by hand.", strings.Join(ports, ", "), name))
}

func (r *lagResource) write(ctx context.Context, m *lagModel, diags *diag.Diagnostics) {
	desired := client.LAGConfig{
		Name:  m.Name.ValueString(),
		Type:  m.Type.ValueString(),
		ID:    int(m.LAGID.ValueInt64()),
		Ports: portRefs(ctx, m.Ports, diags),
	}
	if diags.HasError() {
		return
	}
	var removed []string
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		lags, err := readLAGs(ctx, cl)
		if err != nil {
			return err
		}
		var current *client.LAGConfig
		if l, ok := lags[desired.Name]; ok {
			if l.Type != desired.Type || l.ID != desired.ID {
				return fmt.Errorf("fastiron: LAG %s exists as %s id %d, not %s id %d; import it or change the configuration",
					l.Name, l.Type, l.ID, desired.Type, desired.ID)
			}
			current = &l
		} else if other, taken := client.LAGByID(lags, desired.ID); taken {
			return fmt.Errorf("fastiron: LAG id %d is taken by LAG %s", desired.ID, other.Name)
		}
		cfg, rm, err := client.BuildLAGConfig(current, desired)
		if err != nil {
			return err
		}
		if cfg != "" {
			if err := cl.SendConfig(ctx, cfg); err != nil {
				return err
			}
		}
		removed = rm
		lags, err = readLAGs(ctx, cl)
		if err != nil {
			return err
		}
		got, ok := lags[desired.Name]
		if !ok {
			return fmt.Errorf("fastiron: LAG %s is not in the running config after it was configured", desired.Name)
		}
		if add, remove := client.PortDiff(got.Ports, desired.Ports); len(add) > 0 || len(remove) > 0 {
			return fmt.Errorf("fastiron: LAG %s has ports %v after setting %v", desired.Name, got.Ports, desired.Ports)
		}
		return nil
	})
	warnDisabled(diags, desired.Name, removed)
	if err != nil {
		diags.AddError("Error configuring LAG", err.Error())
		return
	}
	m.ID = types.StringValue(desired.Name)
}

func (r *lagResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m lagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &m, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *lagResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m lagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &m, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *lagResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m lagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var lags map[string]client.LAGConfig
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		lags, err = readLAGs(ctx, cl)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading LAG", err.Error())
		return
	}
	l, ok := lags[m.Name.ValueString()]
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	m.ID = types.StringValue(l.Name)
	m.Type = types.StringValue(l.Type)
	m.LAGID = types.Int64Value(int64(l.ID))
	m.Ports = setOfStrings(ctx, portType{}, l.Ports, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete takes the ports out (the switch disables them) and deletes the
// LAG.
func (r *lagResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m lagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := m.Name.ValueString()
	var removed []string
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		lags, err := readLAGs(ctx, cl)
		if err != nil {
			return err
		}
		l, ok := lags[name]
		if !ok {
			return nil
		}
		cfg, err := client.BuildLAGDelete(l)
		if err != nil {
			return err
		}
		if err := cl.SendConfig(ctx, cfg); err != nil {
			return err
		}
		removed = l.Ports
		lags, err = readLAGs(ctx, cl)
		if err != nil {
			return err
		}
		if _, still := lags[name]; still {
			return fmt.Errorf("fastiron: LAG %s is still there after deleting it", name)
		}
		return nil
	})
	warnDisabled(&resp.Diagnostics, name, removed)
	if err != nil {
		resp.Diagnostics.AddError("Error deleting LAG", err.Error())
	}
}
