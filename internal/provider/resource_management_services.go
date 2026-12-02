package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

// managementServicesID is the id of the singleton.
const managementServicesID = "management_services"

var (
	_ resource.ResourceWithConfigure   = (*managementServicesResource)(nil)
	_ resource.ResourceWithImportState = (*managementServicesResource)(nil)
)

type managementServicesResource struct {
	cfg *Config
}

type managementServicesModel struct {
	ID     types.String `tfsdk:"id"`
	Telnet types.Bool   `tfsdk:"telnet"`
	HTTP   types.Bool   `tfsdk:"http"`
	HTTPS  types.Bool   `tfsdk:"https"`
}

// NewManagementServicesResource returns the fastiron_management_services
// resource.
func NewManagementServicesResource() resource.Resource {
	return &managementServicesResource{}
}

func (r *managementServicesResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_management_services"
}

func serviceFlag(desc string, def bool) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional:    true,
		Computed:    true,
		Default:     booldefault.StaticBool(def),
		Description: fmt.Sprintf("%s Defaults to %t, the firmware default.", desc, def),
	}
}

func (r *managementServicesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Switches the telnet and web management servers on and off. It is a singleton: " +
			"settings left out are held at the firmware default, and destroying the resource puts every one back to it, " +
			"which turns telnet and HTTP **on**. Set them false here rather than destroying the resource to keep them off. " +
			"SSH is not managed: the provider logs in over it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always `" + managementServicesID + "`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"telnet": serviceFlag("Whether the telnet server runs (`telnet server`).", client.DefaultManagementServices.Telnet),
			"http":   serviceFlag("Whether the web management interface answers over HTTP (`web-management http`).", client.DefaultManagementServices.HTTP),
			"https":  serviceFlag("Whether the web management interface answers over HTTPS (`web-management https`).", client.DefaultManagementServices.HTTPS),
		},
	}
}

func (r *managementServicesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

func (r *managementServicesResource) ImportState(ctx context.Context, _ resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), managementServicesID)...)
}

func readManagementServices(ctx context.Context, cl *session) (client.ManagementServices, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return client.ManagementServices{}, err
	}
	if !client.ConfigComplete(output) {
		return client.ManagementServices{}, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	return client.ParseRunningConfigManagementServices(output)
}

// setManagementServices moves the switch to desired and reads back.
func (r *managementServicesResource) setManagementServices(ctx context.Context, desired client.ManagementServices) error {
	return useSwitch(ctx, r.cfg, func(cl *session) error {
		current, err := readManagementServices(ctx, cl)
		if err != nil {
			return err
		}
		if cfg := client.BuildManagementServicesConfig(current, desired); cfg != "" {
			if err := cl.SendConfig(ctx, cfg); err != nil {
				return err
			}
		}
		got, err := readManagementServices(ctx, cl)
		if err != nil {
			return err
		}
		if got != desired {
			return fmt.Errorf("fastiron: management services read back as %+v after setting %+v", got, desired)
		}
		return nil
	})
}

func (r *managementServicesResource) write(ctx context.Context, m *managementServicesModel) error {
	desired := client.ManagementServices{
		Telnet: m.Telnet.ValueBool(),
		HTTP:   m.HTTP.ValueBool(),
		HTTPS:  m.HTTPS.ValueBool(),
	}
	if err := r.setManagementServices(ctx, desired); err != nil {
		return err
	}
	m.ID = types.StringValue(managementServicesID)
	return nil
}

func (r *managementServicesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m managementServicesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting management services", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *managementServicesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m managementServicesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting management services", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *managementServicesResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	var got client.ManagementServices
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		got, err = readManagementServices(ctx, cl)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading management services", err.Error())
		return
	}
	m := managementServicesModel{
		ID:     types.StringValue(managementServicesID),
		Telnet: types.BoolValue(got.Telnet),
		HTTP:   types.BoolValue(got.HTTP),
		HTTPS:  types.BoolValue(got.HTTPS),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete puts every service back to the firmware default.
func (r *managementServicesResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if err := r.setManagementServices(ctx, client.DefaultManagementServices); err != nil {
		resp.Diagnostics.AddError("Error resetting management services", err.Error())
	}
}
