package provider

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

// dhcpSnoopingID is the id of the singleton.
const dhcpSnoopingID = "dhcp_snooping"

var (
	_ resource.ResourceWithConfigure   = (*dhcpSnoopingResource)(nil)
	_ resource.ResourceWithImportState = (*dhcpSnoopingResource)(nil)
)

type dhcpSnoopingResource struct {
	cfg *Config
}

type dhcpSnoopingModel struct {
	ID    types.String `tfsdk:"id"`
	VLANs types.Set    `tfsdk:"vlans"`
}

// NewDHCPSnoopingResource returns the fastiron_dhcp_snooping resource.
func NewDHCPSnoopingResource() resource.Resource {
	return &dhcpSnoopingResource{}
}

func (r *dhcpSnoopingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dhcp_snooping"
}

func (r *dhcpSnoopingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Chooses the VLANs with DHCP snooping on (`ip dhcp snooping vlan`). It is a singleton: " +
			"VLANs left out have snooping turned off, and destroying the resource turns it off everywhere. " +
			"Mark the ports towards the DHCP server trusted with `fastiron_interface`'s `dhcp_snooping_trust`, " +
			"or snooping drops the server's replies.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always `" + dhcpSnoopingID + "`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"vlans": schema.SetAttribute{
				ElementType: types.Int64Type,
				Required:    true,
				Description: "The VLANs to snoop DHCP on, 1 to 4095. Empty turns snooping off everywhere. " +
					"The switch takes a VLAN that does not exist yet; reference `fastiron_vlan` ids to keep the two in step.",
				Validators: []validator.Set{
					setvalidator.ValueInt64sAre(int64validator.Between(1, client.MaxVLAN)),
				},
			},
		},
	}
}

func (r *dhcpSnoopingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

func (r *dhcpSnoopingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), dhcpSnoopingID)...)
}

// readDHCPSnooping returns the sorted VLANs with snooping on.
func readDHCPSnooping(ctx context.Context, cl *session) ([]int, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return nil, err
	}
	if !client.ConfigComplete(output) {
		return nil, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	return client.ParseRunningConfigDHCPSnooping(output)
}

// setDHCPSnooping moves the switch to desired (sorted) and reads back.
func (r *dhcpSnoopingResource) setDHCPSnooping(ctx context.Context, desired []int) error {
	return useSwitch(ctx, r.cfg, func(cl *session) error {
		current, err := readDHCPSnooping(ctx, cl)
		if err != nil {
			return err
		}
		if cfg := client.BuildDHCPSnoopingConfig(current, desired); cfg != "" {
			if err := cl.SendConfig(ctx, cfg); err != nil {
				return err
			}
		}
		got, err := readDHCPSnooping(ctx, cl)
		if err != nil {
			return err
		}
		if !slices.Equal(got, desired) {
			return fmt.Errorf("fastiron: DHCP snooping is on for VLANs %v after setting %v", got, desired)
		}
		return nil
	})
}

func (r *dhcpSnoopingResource) desired(ctx context.Context, m *dhcpSnoopingModel) ([]int, error) {
	var ids []int64
	if d := m.VLANs.ElementsAs(ctx, &ids, false); d.HasError() {
		return nil, fmt.Errorf("fastiron: reading vlans: %v", d)
	}
	out := make([]int, len(ids))
	for i, id := range ids {
		out[i] = int(id)
	}
	slices.Sort(out)
	return out, nil
}

func (r *dhcpSnoopingResource) write(ctx context.Context, m *dhcpSnoopingModel) error {
	desired, err := r.desired(ctx, m)
	if err != nil {
		return err
	}
	if err := r.setDHCPSnooping(ctx, desired); err != nil {
		return err
	}
	m.ID = types.StringValue(dhcpSnoopingID)
	return nil
}

func (r *dhcpSnoopingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m dhcpSnoopingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting DHCP snooping", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *dhcpSnoopingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m dhcpSnoopingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting DHCP snooping", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Read keeps the resource when snooping is off everywhere, as an empty
// set: the singleton always exists, and the diff then shows the VLANs.
func (r *dhcpSnoopingResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	var ids []int
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		ids, err = readDHCPSnooping(ctx, cl)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading DHCP snooping", err.Error())
		return
	}
	vals := make([]int64, len(ids))
	for i, id := range ids {
		vals[i] = int64(id)
	}
	set, d := types.SetValueFrom(ctx, types.Int64Type, vals)
	resp.Diagnostics.Append(d...)
	m := dhcpSnoopingModel{ID: types.StringValue(dhcpSnoopingID), VLANs: set}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete turns snooping off on every VLAN.
func (r *dhcpSnoopingResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if err := r.setDHCPSnooping(ctx, []int{}); err != nil {
		resp.Diagnostics.AddError("Error turning DHCP snooping off", err.Error())
	}
}
