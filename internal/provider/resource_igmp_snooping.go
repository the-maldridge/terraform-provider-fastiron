package provider

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
	_ resource.ResourceWithConfigure   = (*igmpSnoopingResource)(nil)
	_ resource.ResourceWithImportState = (*igmpSnoopingResource)(nil)
)

type igmpSnoopingResource struct {
	cfg *Config
}

type igmpSnoopingModel struct {
	ID      types.String `tfsdk:"id"`
	VLANID  types.Int64  `tfsdk:"vlan_id"`
	Mode    types.String `tfsdk:"mode"`
	Version types.Int64  `tfsdk:"version"`
}

// NewIGMPSnoopingResource returns the fastiron_igmp_snooping resource.
func NewIGMPSnoopingResource() resource.Resource {
	return &igmpSnoopingResource{}
}

func (r *igmpSnoopingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_igmp_snooping"
}

func (r *igmpSnoopingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Turns IGMP snooping on in one VLAN (`multicast passive|active` in the VLAN). The switch then forwards multicast " +
			"only to ports that joined the group and to the port towards the querier, instead of flooding it. " +
			"Destroying the resource turns snooping off in the VLAN. The VLAN must exist; refer to `fastiron_vlan`. " +
			"The switch-wide `ip multicast` and the other per-VLAN `multicast` lines (router ports, static groups, fast leave) are not managed.",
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
			"mode": schema.StringAttribute{
				Required: true,
				Description: "`passive` listens to IGMP; use it where a router or another switch is the querier. " +
					"`active` also sends queries, for a VLAN with no querier; the switch then takes part in the querier election.",
				Validators: []validator.String{
					stringvalidator.OneOf(client.IGMPModes...),
				},
			},
			"version": schema.Int64Attribute{
				Optional:    true,
				Description: "The IGMP version, 2 or 3 (`multicast version`). Unset uses the switch-wide default (2).",
				Validators: []validator.Int64{
					int64validator.OneOf(2, 3),
				},
			},
		},
	}
}

func (r *igmpSnoopingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

func (r *igmpSnoopingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.Atoi(req.ID)
	if err != nil || id < 1 || id > client.MaxVLAN {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("%q is not a VLAN id", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("vlan_id"), int64(id))...)
}

func readIGMP(ctx context.Context, cl *session, vlan int) (client.IGMPConfig, bool, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return client.IGMPConfig{}, false, err
	}
	if !client.ConfigComplete(output) {
		return client.IGMPConfig{}, false, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	all, err := client.ParseRunningConfigIGMP(output)
	if err != nil {
		return client.IGMPConfig{}, false, err
	}
	c, ok := all[vlan]
	return c, ok, nil
}

// setIGMP moves the VLAN to desired and reads back. A VLAN that does
// not exist is an error: "vlan N" would create it.
func (r *igmpSnoopingResource) setIGMP(ctx context.Context, desired client.IGMPConfig, missingOK bool) error {
	return useSwitch(ctx, r.cfg, func(cl *session) error {
		current, ok, err := readIGMP(ctx, cl, desired.VLAN)
		if err != nil {
			return err
		}
		if !ok {
			if missingOK {
				return nil
			}
			return fmt.Errorf("fastiron: VLAN %d does not exist; create it with fastiron_vlan first", desired.VLAN)
		}
		if cfg := client.BuildIGMPConfig(current, desired); cfg != "" {
			if err := cl.SendConfig(ctx, cfg); err != nil {
				return err
			}
		}
		got, _, err := readIGMP(ctx, cl, desired.VLAN)
		if err != nil {
			return err
		}
		if got != desired {
			return fmt.Errorf("fastiron: VLAN %d IGMP snooping reads back as %+v after setting %+v", desired.VLAN, got, desired)
		}
		return nil
	})
}

func (r *igmpSnoopingResource) write(ctx context.Context, m *igmpSnoopingModel) error {
	desired := client.IGMPConfig{VLAN: int(m.VLANID.ValueInt64()), Mode: m.Mode.ValueString(), Version: int(m.Version.ValueInt64())}
	if err := r.setIGMP(ctx, desired, false); err != nil {
		return err
	}
	m.ID = types.StringValue(strconv.Itoa(desired.VLAN))
	return nil
}

func (r *igmpSnoopingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m igmpSnoopingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting IGMP snooping", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *igmpSnoopingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m igmpSnoopingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting IGMP snooping", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Read removes the resource when the VLAN is gone or snooping is off in
// it.
func (r *igmpSnoopingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m igmpSnoopingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vlan := int(m.VLANID.ValueInt64())
	var got client.IGMPConfig
	var ok bool
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		got, ok, err = readIGMP(ctx, cl, vlan)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading IGMP snooping", err.Error())
		return
	}
	if !ok || got.Mode == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	m.ID = types.StringValue(strconv.Itoa(vlan))
	m.Mode = types.StringValue(got.Mode)
	m.Version = types.Int64Null()
	if got.Version != 0 {
		m.Version = types.Int64Value(int64(got.Version))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete turns snooping off in the VLAN and drops its version line.
func (r *igmpSnoopingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m igmpSnoopingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.setIGMP(ctx, client.IGMPConfig{VLAN: int(m.VLANID.ValueInt64())}, true); err != nil {
		resp.Diagnostics.AddError("Error turning IGMP snooping off", err.Error())
	}
}
