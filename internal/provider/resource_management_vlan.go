package provider

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = (*managementVLANResource)(nil)
	_ resource.ResourceWithImportState = (*managementVLANResource)(nil)
)

type managementVLANResource struct {
	cfg *Config
}

type managementVLANModel struct {
	ID     types.String `tfsdk:"id"`
	VLANID types.Int64  `tfsdk:"vlan_id"`
}

// NewManagementVLANResource returns the fastiron_management_vlan resource.
func NewManagementVLANResource() resource.Resource {
	return &managementVLANResource{}
}

func (r *managementVLANResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_management_vlan"
}

func (r *managementVLANResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Chooses the management VLAN, the one VLAN marked `management-vlan` in the running config. " +
			"It is a singleton: the switch has at most one. The VLAN must already exist; " +
			"reference a `fastiron_vlan` resource's `vlan_id` so Terraform creates it first. " +
			"Changing or destroying this resource changes which VLAN the switch is managed through, and with it the switch's IP address " +
			"(the DHCP-learned address and default gateway follow the management VLAN): the switch is no longer reachable on the old network. " +
			"FastIron refuses to mark a second VLAN, so a change first unmarks the old VLAN, leaving the switch briefly without a management VLAN. " +
			"Make such changes over the console (the provider's `serial_device`), not over SSH to the address that is about to go away.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The management VLAN identifier, as a string.",
				// No UseStateForUnknown: the id changes with the value.
			},
			"vlan_id": schema.Int64Attribute{
				Required:    true,
				Description: "The VLAN to manage the switch through, 1 to 4095. It must exist.",
				Validators: []validator.Int64{
					int64validator.Between(1, client.MaxVLAN),
				},
			},
		},
	}
}

func (r *managementVLANResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

func (r *managementVLANResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// readManagementVLAN returns the VLANs of the running config and the id
// of the management VLAN among them, 0 when there is none.
func readManagementVLAN(ctx context.Context, cl *session) (map[int]client.VLANConfig, int, error) {
	vlans, err := readVLANs(ctx, cl)
	if err != nil {
		return nil, 0, err
	}
	id, err := client.ManagementVLAN(vlans)
	return vlans, id, err
}

// setManagementVLAN makes id the management VLAN. The switch refuses a
// second one ("ERROR: MANAGEMENT VLAN has been configured as 10"), so the
// VLAN that has the mark loses it first, and the switch is without a
// management VLAN until the new one is marked. Then it reads back.
func setManagementVLAN(ctx context.Context, cl *session, id int) error {
	vlans, current, err := readManagementVLAN(ctx, cl)
	if err != nil {
		return err
	}
	if _, ok := vlans[id]; !ok {
		return fmt.Errorf("fastiron: VLAN %d does not exist; create it first (fastiron_vlan)", id)
	}
	if current == id {
		return nil
	}
	if current != 0 {
		if err := cl.SendConfig(ctx, client.BuildManagementVLANConfig(current, false)); err != nil {
			return err
		}
	}
	if err := cl.SendConfig(ctx, client.BuildManagementVLANConfig(id, true)); err != nil {
		return err
	}
	_, got, err := readManagementVLAN(ctx, cl)
	if err != nil {
		return err
	}
	if got != id {
		return fmt.Errorf("fastiron: management VLAN is %d after setting it to %d", got, id)
	}
	return nil
}

func (r *managementVLANResource) write(ctx context.Context, m *managementVLANModel) error {
	id := int(m.VLANID.ValueInt64())
	if err := useSwitch(ctx, r.cfg, func(cl *session) error {
		return setManagementVLAN(ctx, cl, id)
	}); err != nil {
		return err
	}
	m.ID = types.StringValue(strconv.Itoa(id))
	return nil
}

func (r *managementVLANResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m managementVLANModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting the management VLAN", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *managementVLANResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m managementVLANModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting the management VLAN", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *managementVLANResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var id int
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		_, id, err = readManagementVLAN(ctx, cl)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading the management VLAN", err.Error())
		return
	}
	if id == 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	m := managementVLANModel{ID: types.StringValue(strconv.Itoa(id)), VLANID: types.Int64Value(int64(id))}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete unmarks the management VLAN ("no management-vlan"), whichever
// VLAN holds the mark. None marked is success.
func (r *managementVLANResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		_, id, err := readManagementVLAN(ctx, cl)
		if err != nil || id == 0 {
			return err
		}
		if err := cl.SendConfig(ctx, client.BuildManagementVLANConfig(id, false)); err != nil {
			return err
		}
		_, id, err = readManagementVLAN(ctx, cl)
		if err != nil {
			return err
		}
		if id != 0 {
			return fmt.Errorf("fastiron: VLAN %d is still the management VLAN after no management-vlan", id)
		}
		return nil
	})
	if err != nil {
		resp.Diagnostics.AddError("Error removing the management VLAN", err.Error())
	}
}
