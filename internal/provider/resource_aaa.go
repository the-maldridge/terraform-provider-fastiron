package provider

import (
	"context"
	"fmt"
	"reflect"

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

// aaaID is the id of the singleton.
const aaaID = "aaa"

var (
	_ resource.ResourceWithConfigure   = (*aaaResource)(nil)
	_ resource.ResourceWithImportState = (*aaaResource)(nil)
)

type aaaResource struct {
	cfg *Config
}

type aaaModel struct {
	ID                 types.String `tfsdk:"id"`
	Login              types.List   `tfsdk:"login"`
	WebServer          types.List   `tfsdk:"web_server"`
	LoginPrivilegeMode types.Bool   `tfsdk:"login_privilege_mode"`
	EnableConsole      types.Bool   `tfsdk:"enable_console"`
}

// NewAAAResource returns the fastiron_aaa resource.
func NewAAAResource() resource.Resource {
	return &aaaResource{}
}

func (r *aaaResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_aaa"
}

func methodList(desc string) schema.ListAttribute {
	return schema.ListAttribute{
		ElementType: types.StringType,
		Optional:    true,
		Description: desc + " Methods are tried in order, each named at most once: one of `enable`, `line`, `local`, `none`, `radius`, `tacacs`, `tacacs+`. " +
			"Unset means no list (the firmware default).",
		Validators: []validator.List{
			listvalidator.SizeAtLeast(1),
			listvalidator.UniqueValues(),
			listvalidator.ValueStringsAre(stringvalidator.OneOf(client.AAAMethods...)),
		},
	}
}

func (r *aaaResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages how logins are authenticated (`aaa authentication`). It is a singleton: " +
			"settings left out are held at the firmware default, and destroying the resource removes every line it manages. " +
			"A wrong change here can lock everyone out, the provider included: make it over the console (the provider's `serial_device`) " +
			"with `enable_console` false, or keep a second session open. Lists for `enable`, `snmp-server` and `dot1x` are not managed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always `" + aaaID + "`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"login":      methodList("How SSH and telnet logins (and the console's, with `enable_console`) are authenticated (`aaa authentication login default`)."),
			"web_server": methodList("How web management logins are authenticated (`aaa authentication web-server default`)."),
			"login_privilege_mode": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether a login lands in privileged exec (`aaa authentication login privilege-mode`). Defaults to false.",
			},
			"enable_console": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether the serial console authenticates through `login` too (`enable aaa console`). Defaults to false.",
			},
		},
	}
}

func (r *aaaResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

func (r *aaaResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), aaaID)...)
}

func readAAA(ctx context.Context, cl *session) (client.AAAConfig, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return client.AAAConfig{}, err
	}
	if !client.ConfigComplete(output) {
		return client.AAAConfig{}, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	return client.ParseRunningConfigAAA(output)
}

// setAAA moves the switch to desired and reads back.
func (r *aaaResource) setAAA(ctx context.Context, desired client.AAAConfig) error {
	return useSwitch(ctx, r.cfg, func(cl *session) error {
		current, err := readAAA(ctx, cl)
		if err != nil {
			return err
		}
		if cfg := client.BuildAAAConfig(current, desired); cfg != "" {
			if err := cl.SendConfig(ctx, cfg); err != nil {
				return err
			}
		}
		got, err := readAAA(ctx, cl)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(got, desired) {
			return fmt.Errorf("fastiron: AAA reads back as %+v after setting %+v", got, desired)
		}
		return nil
	})
}

func listStrings(ctx context.Context, l types.List) ([]string, error) {
	if l.IsNull() || l.IsUnknown() {
		return nil, nil
	}
	var out []string
	if d := l.ElementsAs(ctx, &out, false); d.HasError() {
		return nil, fmt.Errorf("fastiron: reading a method list: %v", d)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func (r *aaaResource) write(ctx context.Context, m *aaaModel) error {
	login, err := listStrings(ctx, m.Login)
	if err != nil {
		return err
	}
	web, err := listStrings(ctx, m.WebServer)
	if err != nil {
		return err
	}
	desired := client.AAAConfig{
		Login:              login,
		WebServer:          web,
		LoginPrivilegeMode: m.LoginPrivilegeMode.ValueBool(),
		EnableConsole:      m.EnableConsole.ValueBool(),
	}
	if err := r.setAAA(ctx, desired); err != nil {
		return err
	}
	m.ID = types.StringValue(aaaID)
	return nil
}

func (r *aaaResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m aaaModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting AAA", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *aaaResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m aaaModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting AAA", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func stringList(ctx context.Context, s []string) (types.List, error) {
	if s == nil {
		return types.ListNull(types.StringType), nil
	}
	l, d := types.ListValueFrom(ctx, types.StringType, s)
	if d.HasError() {
		return l, fmt.Errorf("fastiron: building a method list: %v", d)
	}
	return l, nil
}

func (r *aaaResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	var got client.AAAConfig
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		got, err = readAAA(ctx, cl)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading AAA", err.Error())
		return
	}
	login, err := stringList(ctx, got.Login)
	if err != nil {
		resp.Diagnostics.AddError("Error reading AAA", err.Error())
		return
	}
	web, err := stringList(ctx, got.WebServer)
	if err != nil {
		resp.Diagnostics.AddError("Error reading AAA", err.Error())
		return
	}
	m := aaaModel{
		ID:                 types.StringValue(aaaID),
		Login:              login,
		WebServer:          web,
		LoginPrivilegeMode: types.BoolValue(got.LoginPrivilegeMode),
		EnableConsole:      types.BoolValue(got.EnableConsole),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete removes every line the resource manages.
func (r *aaaResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if err := r.setAAA(ctx, client.AAAConfig{}); err != nil {
		resp.Diagnostics.AddError("Error removing AAA", err.Error())
	}
}
