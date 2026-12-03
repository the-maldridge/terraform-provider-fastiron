package provider

import (
	"context"
	"fmt"
	"reflect"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

var (
	_ resource.ResourceWithConfigure      = (*spanningTreeResource)(nil)
	_ resource.ResourceWithImportState    = (*spanningTreeResource)(nil)
	_ resource.ResourceWithValidateConfig = (*spanningTreeResource)(nil)
)

type spanningTreeResource struct {
	cfg *Config
}

type spanningTreeModel struct {
	ID             types.String `tfsdk:"id"`
	VLANID         types.Int64  `tfsdk:"vlan_id"`
	Enabled        types.Bool   `tfsdk:"enabled"`
	Protocol       types.String `tfsdk:"protocol"`
	Priority       types.Int64  `tfsdk:"priority"`
	PortPriorities types.Map    `tfsdk:"port_priorities"`
}

// NewSpanningTreeResource returns the fastiron_spanning_tree resource.
func NewSpanningTreeResource() resource.Resource {
	return &spanningTreeResource{}
}

func (r *spanningTreeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_spanning_tree"
}

func (r *spanningTreeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the spanning tree of one VLAN. FastIron runs a separate tree per VLAN, 802.1D by default, " +
			"so a VLAN without this resource keeps that default. Settings left out are held at the default, and destroying the resource " +
			"puts the VLAN back to it. The VLAN must exist; refer to `fastiron_vlan` so it is created first. " +
			"**Any change re-converges the VLAN's ports**, which can stop traffic for up to about 30 seconds with 802.1D: " +
			"make changes to a VLAN carrying the provider's own session over the console. " +
			"Changing the protocol or turning the tree back on resets the priorities on the switch; the provider sends them again. " +
			"Per-port protections (root guard, BPDU guard, edge ports) are on `fastiron_interface`. Switch-wide `spanning-tree single` is not supported.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The VLAN id, as a string.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"vlan_id": schema.Int64Attribute{
				Required:    true,
				Description: "The VLAN, 1 to 4095.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
				Validators: []validator.Int64{
					int64validator.Between(1, client.MaxVLAN),
				},
			},
			"enabled": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "Whether the VLAN runs spanning tree; false is `no spanning-tree`. Defaults to true. With false, leave `priority` and `port_priorities` at their defaults.",
			},
			"protocol": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(client.STP8021D),
				Description: "`802-1d` (classic STP, the default) or `802-1w` (rapid STP, `spanning-tree 802-1w`).",
				Validators: []validator.String{
					stringvalidator.OneOf(client.STP8021D, client.STP8021W),
				},
			},
			"priority": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(client.DefaultSTPPriority),
				Description: "The bridge priority, 0 to 65535; lower wins the root election. Defaults to 32768.",
				Validators: []validator.Int64{
					int64validator.Between(0, 65535),
				},
			},
			"port_priorities": schema.MapAttribute{
				ElementType: types.Int64Type,
				Optional:    true,
				Computed:    true,
				Default:     mapdefault.StaticValue(types.MapValueMust(types.Int64Type, map[string]attr.Value{})),
				Description: "Port priorities in this VLAN, keyed by port (`unit/slot/port`), 0 to 255; lower is preferred. " +
					"Ports left out have the default (128).",
				Validators: []validator.Map{
					mapvalidator.KeysAre(stringFunc{desc: "must be a canonical port such as 1/1/12", check: func(s string) error {
						ref, err := client.ParsePortRef(s)
						if err == nil && ref != s {
							err = fmt.Errorf("write it as %s", ref)
						}
						return err
					}}),
					mapvalidator.ValueInt64sAre(int64validator.Between(0, 255)),
				},
			},
		},
	}
}

func (r *spanningTreeResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m spanningTreeModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.Enabled.IsNull() || m.Enabled.IsUnknown() || m.Enabled.ValueBool() {
		return
	}
	if !m.Priority.IsNull() || (!m.PortPriorities.IsNull() && len(m.PortPriorities.Elements()) > 0) || !m.Protocol.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("enabled"), "Settings on a VLAN without spanning tree",
			"With enabled = false, leave protocol, priority and port_priorities unset: the switch keeps none of them.")
	}
}

func (r *spanningTreeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

// ImportState takes the VLAN id.
func (r *spanningTreeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.Atoi(req.ID)
	if err != nil || id < 1 || id > client.MaxVLAN {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("%q is not a VLAN id", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("vlan_id"), int64(id))...)
}

// readSTP returns the spanning tree of the VLAN, and whether the VLAN
// exists.
func readSTP(ctx context.Context, cl *session, vlan int) (client.STPConfig, bool, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return client.STPConfig{}, false, err
	}
	if !client.ConfigComplete(output) {
		return client.STPConfig{}, false, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	all, err := client.ParseRunningConfigSTP(output)
	if err != nil {
		return client.STPConfig{}, false, err
	}
	c, ok := all[vlan]
	return c, ok, nil
}

// setSTP moves the VLAN's spanning tree to desired and reads back. A
// VLAN that does not exist is an error: "vlan N" would create it.
func (r *spanningTreeResource) setSTP(ctx context.Context, desired client.STPConfig) error {
	return useSwitch(ctx, r.cfg, func(cl *session) error {
		current, ok, err := readSTP(ctx, cl, desired.VLAN)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("fastiron: VLAN %d does not exist; create it with fastiron_vlan first", desired.VLAN)
		}
		if cfg := client.BuildSTPConfig(current, desired); cfg != "" {
			if err := cl.SendConfig(ctx, cfg); err != nil {
				return err
			}
		}
		got, _, err := readSTP(ctx, cl, desired.VLAN)
		if err != nil {
			return err
		}
		if !stpEqual(got, desired) {
			return fmt.Errorf("fastiron: VLAN %d spanning tree reads back as %+v after setting %+v", desired.VLAN, got, desired)
		}
		return nil
	})
}

// stpEqual compares two spanning trees; with spanning tree off only that
// counts.
func stpEqual(a, b client.STPConfig) bool {
	if a.Disabled || b.Disabled {
		return a.Disabled == b.Disabled
	}
	return a.Protocol == b.Protocol && a.Priority == b.Priority && reflect.DeepEqual(a.PortPriorities, b.PortPriorities)
}

func (r *spanningTreeResource) desired(ctx context.Context, m *spanningTreeModel) (client.STPConfig, error) {
	c := client.STPConfig{
		VLAN:           int(m.VLANID.ValueInt64()),
		Disabled:       !m.Enabled.ValueBool(),
		Protocol:       m.Protocol.ValueString(),
		Priority:       int(m.Priority.ValueInt64()),
		PortPriorities: map[string]int{},
	}
	var ports map[string]int64
	if d := m.PortPriorities.ElementsAs(ctx, &ports, false); d.HasError() {
		return c, fmt.Errorf("fastiron: reading port_priorities: %v", d)
	}
	for p, n := range ports {
		c.PortPriorities[p] = int(n)
	}
	return c, nil
}

func (r *spanningTreeResource) write(ctx context.Context, m *spanningTreeModel) error {
	desired, err := r.desired(ctx, m)
	if err != nil {
		return err
	}
	if err := r.setSTP(ctx, desired); err != nil {
		return err
	}
	m.ID = types.StringValue(strconv.Itoa(desired.VLAN))
	return nil
}

func (r *spanningTreeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m spanningTreeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting spanning tree", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *spanningTreeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m spanningTreeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting spanning tree", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *spanningTreeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m spanningTreeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vlan := int(m.VLANID.ValueInt64())
	var got client.STPConfig
	var ok bool
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		got, ok, err = readSTP(ctx, cl, vlan)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading spanning tree", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	if got.Disabled {
		// The switch keeps no protocol or priorities for a VLAN without
		// spanning tree; report the defaults the configuration must have.
		def := client.DefaultSTP(vlan)
		got.Protocol, got.Priority, got.PortPriorities = def.Protocol, def.Priority, def.PortPriorities
	}
	ports := make(map[string]int64, len(got.PortPriorities))
	for p, n := range got.PortPriorities {
		ports[p] = int64(n)
	}
	pm, d := types.MapValueFrom(ctx, types.Int64Type, ports)
	resp.Diagnostics.Append(d...)
	m.ID = types.StringValue(strconv.Itoa(vlan))
	m.Enabled = types.BoolValue(!got.Disabled)
	m.Protocol = types.StringValue(got.Protocol)
	m.Priority = types.Int64Value(int64(got.Priority))
	m.PortPriorities = pm
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete puts the VLAN back to the default spanning tree, if the VLAN
// is still there.
func (r *spanningTreeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m spanningTreeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vlan := int(m.VLANID.ValueInt64())
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		current, ok, err := readSTP(ctx, cl, vlan)
		if err != nil || !ok {
			return err
		}
		if cfg := client.BuildSTPConfig(current, client.DefaultSTP(vlan)); cfg != "" {
			if err := cl.SendConfig(ctx, cfg); err != nil {
				return err
			}
		}
		got, ok, err := readSTP(ctx, cl, vlan)
		if err != nil || !ok {
			return err
		}
		if !stpEqual(got, client.DefaultSTP(vlan)) {
			return fmt.Errorf("fastiron: VLAN %d spanning tree reads back as %+v after resetting it", vlan, got)
		}
		return nil
	})
	if err != nil {
		resp.Diagnostics.AddError("Error resetting spanning tree", err.Error())
	}
}
