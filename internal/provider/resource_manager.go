package provider

import (
	"context"
	"fmt"
	"reflect"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

// managerID is the id of the singleton.
const managerID = "manager"

// registrarHostRe is a host name or IPv4 address, as the provider
// accepts it for the registrar.
var registrarHostRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

var (
	_ resource.ResourceWithConfigure      = (*managerResource)(nil)
	_ resource.ResourceWithImportState    = (*managerResource)(nil)
	_ resource.ResourceWithValidateConfig = (*managerResource)(nil)
)

type managerResource struct {
	cfg *Config
}

type managerModel struct {
	ID            types.String `tfsdk:"id"`
	Enabled       types.Bool   `tfsdk:"enabled"`
	Registrar     types.Bool   `tfsdk:"registrar"`
	RegistrarHost types.String `tfsdk:"registrar_host"`
	PortList      types.List   `tfsdk:"port_list"`
}

// NewManagerResource returns the fastiron_manager resource.
func NewManagerResource() resource.Resource {
	return &managerResource{}
}

func (r *managerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_manager"
}

func (r *managerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Configures the RUCKUS SmartZone / cloud management agent (`manager`). It is a singleton: " +
			"settings left out take the value the switch has with no `manager` lines (agent enabled, registrar off, no port list), " +
			"and destroying the resource puts them back to that. " +
			"With `registrar` on, the switch looks for a controller on the internet every few minutes; `enabled = false` " +
			"(`manager disable`) stops the agent. Changing `port_list` disables the agent for the change, because the switch only takes it while disabled; " +
			"re-enabling it afterwards takes about 70 seconds on icx00, which holds `no manager disable` that long.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always `" + managerID + "`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"enabled": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "Whether the agent runs; false is `manager disable`. Defaults to true.",
			},
			"registrar": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether the switch finds its controller through the switch registrar (`manager registrar`). Defaults to false.",
			},
			"registrar_host": schema.StringAttribute{
				Optional: true,
				Description: "The registrar's host (`manager registrar <host>`). Unset means the switch's default, " +
					"`sw-registrar.ruckuswireless.com`. Needs `registrar = true`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(registrarHostRe, "must be a host name or IPv4 address"),
				},
			},
			"port_list": schema.ListAttribute{
				ElementType: types.Int64Type,
				Optional:    true,
				Description: "The controller ports to try, in order (`manager port-list`). Unset means none, which the switch's help says is port 443.",
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.UniqueValues(),
					listvalidator.ValueInt64sAre(int64validator.Between(1, 65535)),
				},
			},
		},
	}
}

func (r *managerResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m managerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !m.RegistrarHost.IsNull() && !m.Registrar.IsUnknown() && !m.Registrar.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("registrar_host"), "registrar_host needs registrar",
			"Set registrar = true to use a registrar host.")
	}
}

func (r *managerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

func (r *managerResource) ImportState(ctx context.Context, _ resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), managerID)...)
}

func readManager(ctx context.Context, cl *session) (client.ManagerConfig, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return client.ManagerConfig{}, err
	}
	if !client.ConfigComplete(output) {
		return client.ManagerConfig{}, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	return client.ParseRunningConfigManager(output)
}

// setManager moves the switch to desired and reads back.
func (r *managerResource) setManager(ctx context.Context, desired client.ManagerConfig) error {
	return useSwitch(ctx, r.cfg, func(cl *session) error {
		current, err := readManager(ctx, cl)
		if err != nil {
			return err
		}
		if cfg := client.BuildManagerConfig(current, desired); cfg != "" {
			if err := cl.SendConfig(ctx, cfg); err != nil {
				return err
			}
		}
		got, err := readManager(ctx, cl)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(got, desired) {
			return fmt.Errorf("fastiron: manager reads back as %v after setting %v", got, desired)
		}
		return nil
	})
}

func (r *managerResource) write(ctx context.Context, m *managerModel) error {
	desired := client.ManagerConfig{
		Disabled:      !m.Enabled.ValueBool(),
		Registrar:     m.Registrar.ValueBool(),
		RegistrarHost: m.RegistrarHost.ValueString(),
	}
	if !m.PortList.IsNull() && !m.PortList.IsUnknown() {
		var ports []int64
		if d := m.PortList.ElementsAs(ctx, &ports, false); d.HasError() {
			return fmt.Errorf("fastiron: reading port_list: %v", d)
		}
		for _, p := range ports {
			desired.PortList = append(desired.PortList, int(p))
		}
	}
	if err := r.setManager(ctx, desired); err != nil {
		return err
	}
	m.ID = types.StringValue(managerID)
	return nil
}

func (r *managerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m managerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting manager", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *managerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m managerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting manager", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *managerResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	var got client.ManagerConfig
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		got, err = readManager(ctx, cl)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading manager", err.Error())
		return
	}
	m := managerModel{
		ID:            types.StringValue(managerID),
		Enabled:       types.BoolValue(!got.Disabled),
		Registrar:     types.BoolValue(got.Registrar),
		RegistrarHost: types.StringNull(),
		PortList:      types.ListNull(types.Int64Type),
	}
	if got.RegistrarHost != "" {
		m.RegistrarHost = types.StringValue(got.RegistrarHost)
	}
	if len(got.PortList) > 0 {
		ports := make([]int64, len(got.PortList))
		for i, p := range got.PortList {
			ports[i] = int64(p)
		}
		l, d := types.ListValueFrom(ctx, types.Int64Type, ports)
		resp.Diagnostics.Append(d...)
		m.PortList = l
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete removes every manager line the resource manages.
func (r *managerResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if err := r.setManager(ctx, client.ManagerConfig{}); err != nil {
		resp.Diagnostics.AddError("Error resetting manager", err.Error())
	}
}
