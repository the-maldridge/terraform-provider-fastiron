package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = (*interfaceResource)(nil)
	_ resource.ResourceWithImportState = (*interfaceResource)(nil)
)

type interfaceResource struct {
	cfg *Config
}

type interfaceModel struct {
	ID                types.String `tfsdk:"id"`
	Port              portValue    `tfsdk:"port"`
	Name              types.String `tfsdk:"name"`
	Enabled           types.Bool   `tfsdk:"enabled"`
	DHCPSnoopingTrust types.Bool   `tfsdk:"dhcp_snooping_trust"`
	Speed             types.String `tfsdk:"speed"`
	STPRootProtect    types.Bool   `tfsdk:"stp_root_protect"`
	STPBPDUGuard      types.Bool   `tfsdk:"stp_bpdu_guard"`
	STPAdminEdgePort  types.Bool   `tfsdk:"stp_admin_edge_port"`
}

// NewInterfaceResource returns the fastiron_interface resource.
func NewInterfaceResource() resource.Resource {
	return &interfaceResource{}
}

// portNameRe is a port name as this provider accepts it: printable
// ASCII, no surrounding spaces (the running config drops trailing ones),
// no "?" (the CLI answers it with help) and no quotes. The 64 character
// limit is conservative, not measured.
var portNameRe = regexp.MustCompile(`^[!#-/0-9:->@-~]([ !#-/0-9:->@-~]{0,62}[!#-/0-9:->@-~])?$`)

func validatePortName(name string) error {
	if !portNameRe.MatchString(name) {
		return fmt.Errorf("must be 1 to 64 printable characters, without surrounding spaces, '?' or '\"'")
	}
	return nil
}

func (r *interfaceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_interface"
}

func (r *interfaceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the settings of one Ethernet port. The port always exists: creating the resource adopts it, " +
			"every setting left out is held at its default, and destroying the resource puts the port back to its defaults. " +
			"VLAN membership is managed by `fastiron_vlan`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The port, as `unit/slot/port`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"port": schema.StringAttribute{
				CustomType:  portType{},
				Required:    true,
				Description: "The port, as `unit/slot/port` such as `1/3/1`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringFunc{desc: "must be a port of the form unit/slot/port, such as 1/1/12", check: validatePort},
				},
			},
			"name": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(""),
				Description: "The port name (`port-name`), 1 to 64 printable characters. " +
					"Unset or empty means no name.",
				Validators: []validator.String{
					stringFunc{desc: "must be 1 to 64 printable characters", check: func(s string) error {
						if s == "" {
							return nil
						}
						return validatePortName(s)
					}},
				},
			},
			"enabled": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "Whether the port is enabled; false is `disable`. Defaults to true.",
			},
			"speed": schema.StringAttribute{
				Optional: true,
				Description: "Forces the port's speed and duplex (`speed-duplex`), such as `1000-full` to run an SFP+ port at 1G. " +
					"One of `" + strings.Join(client.Speeds, "`, `") + "`; the switch refuses a value the port cannot do. " +
					"Unset means the port's default, which `speed-duplex` calls `auto` on copper ports and `optic` (set by the optic) on SFP+ ports.",
				Validators: []validator.String{
					stringvalidator.OneOf(client.Speeds...),
				},
			},
			"dhcp_snooping_trust": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether DHCP snooping trusts the port (`dhcp snooping trust`), as an uplink towards the DHCP server should be. Defaults to false.",
			},
			"stp_root_protect": flagAttribute("Whether the port refuses to become a path to a new root bridge (`spanning-tree root-protect`), " +
				"for ports facing switches that must never be root. Defaults to false."),
			"stp_bpdu_guard": flagAttribute("Whether the port is disabled when it receives a spanning-tree BPDU (`stp-bpdu-guard`), " +
				"for edge ports where no switch belongs. Defaults to false."),
			"stp_admin_edge_port": flagAttribute("Whether the port is an 802.1w edge port that forwards at once (`spanning-tree 802-1w admin-edge-port`), " +
				"for ports to hosts. It applies in VLANs running 802.1w. Defaults to false."),
		},
	}
}

func flagAttribute(desc string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional:    true,
		Computed:    true,
		Default:     booldefault.StaticBool(false),
		Description: desc,
	}
}

func (r *interfaceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

// ImportState takes the port as the id.
func (r *interfaceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	port, err := client.ParsePortRef(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), port)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("port"), port)...)
}

// readInterface returns the port's settings from the running config; a
// port with no block is at its defaults.
func readInterface(ctx context.Context, cl *session, port string) (client.InterfaceConfig, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return client.InterfaceConfig{}, err
	}
	if !client.ConfigComplete(output) {
		return client.InterfaceConfig{}, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	ifaces, err := client.ParseRunningConfigInterfaces(output)
	if err != nil {
		return client.InterfaceConfig{}, err
	}
	if c, ok := ifaces[port]; ok {
		return c, nil
	}
	return client.InterfaceConfig{Port: port}, nil
}

// applyInterface moves the port to desired and reads it back.
func (r *interfaceResource) applyInterface(ctx context.Context, desired client.InterfaceConfig) error {
	return useSwitch(ctx, r.cfg, func(cl *session) error {
		current, err := readInterface(ctx, cl, desired.Port)
		if err != nil {
			return err
		}
		if cfg := client.BuildInterfaceConfig(current, desired); cfg != "" {
			if err := cl.SendConfig(ctx, cfg); err != nil {
				return err
			}
		}
		got, err := readInterface(ctx, cl, desired.Port)
		if err != nil {
			return err
		}
		if got != desired {
			return fmt.Errorf("fastiron: port %s reads back as %+v after setting %+v", desired.Port, got, desired)
		}
		return nil
	})
}

func desiredInterface(m *interfaceModel) (client.InterfaceConfig, error) {
	port, err := client.ParsePortRef(m.Port.ValueString())
	if err != nil {
		return client.InterfaceConfig{}, err
	}
	return client.InterfaceConfig{
		Port:              port,
		Name:              m.Name.ValueString(),
		Disabled:          !m.Enabled.ValueBool(),
		DHCPSnoopingTrust: m.DHCPSnoopingTrust.ValueBool(),
		Speed:             m.Speed.ValueString(),
		STPRootProtect:    m.STPRootProtect.ValueBool(),
		STPBPDUGuard:      m.STPBPDUGuard.ValueBool(),
		STPAdminEdgePort:  m.STPAdminEdgePort.ValueBool(),
	}, nil
}

func (r *interfaceResource) write(ctx context.Context, m *interfaceModel) error {
	desired, err := desiredInterface(m)
	if err != nil {
		return err
	}
	if err := r.applyInterface(ctx, desired); err != nil {
		return err
	}
	m.ID = types.StringValue(desired.Port)
	return nil
}

func (r *interfaceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m interfaceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error configuring interface", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *interfaceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m interfaceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error configuring interface", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *interfaceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m interfaceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	port, err := client.ParsePortRef(m.Port.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading interface", err.Error())
		return
	}
	var got client.InterfaceConfig
	err = useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		got, err = readInterface(ctx, cl, port)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading interface", err.Error())
		return
	}
	m.ID = types.StringValue(port)
	m.Name = types.StringValue(got.Name)
	m.Enabled = types.BoolValue(!got.Disabled)
	m.DHCPSnoopingTrust = types.BoolValue(got.DHCPSnoopingTrust)
	m.STPRootProtect = types.BoolValue(got.STPRootProtect)
	m.STPBPDUGuard = types.BoolValue(got.STPBPDUGuard)
	m.STPAdminEdgePort = types.BoolValue(got.STPAdminEdgePort)
	m.Speed = types.StringNull()
	if got.Speed != "" {
		m.Speed = types.StringValue(got.Speed)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete puts the port back to its defaults.
func (r *interfaceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m interfaceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	port, err := client.ParsePortRef(m.Port.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error resetting interface", err.Error())
		return
	}
	if err := r.applyInterface(ctx, client.InterfaceConfig{Port: port}); err != nil {
		resp.Diagnostics.AddError("Error resetting interface", err.Error())
	}
}
