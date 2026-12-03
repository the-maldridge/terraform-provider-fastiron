package provider

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

// ntpID is the id of the singleton.
const ntpID = "ntp"

// ntpServerRe is an IPv4 or IPv6 address or a host name, as "server"
// takes them ("server ?": domain name, A.B.C.D, X:X::X:X).
var ntpServerRe = regexp.MustCompile(`^[A-Za-z0-9.:-]{1,253}$`)

var (
	_ resource.ResourceWithConfigure   = (*ntpResource)(nil)
	_ resource.ResourceWithImportState = (*ntpResource)(nil)
)

type ntpResource struct {
	cfg *Config
}

type ntpModel struct {
	ID         types.String `tfsdk:"id"`
	Timezone   types.String `tfsdk:"timezone"`
	SummerTime types.Bool   `tfsdk:"summer_time"`
	Servers    types.Set    `tfsdk:"servers"`
}

// NewNTPResource returns the fastiron_ntp resource.
func NewNTPResource() resource.Resource {
	return &ntpResource{}
}

func (r *ntpResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ntp"
}

func (r *ntpResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the switch's time: its timezone (`clock timezone`), summer time (`clock summer-time`) and the servers " +
			"of the `ntp` block. It is a singleton: settings left out are held at the firmware default, and destroying the resource " +
			"puts them back (GMT, no summer time, no servers). Other lines of the `ntp` block (authentication, peers, `disable serve`) " +
			"are left alone. The switch serves NTP to clients by default once the block exists. " +
			"FastIron may not step a clock that is far off; if `show ntp associations` never shows a `*`, set the clock once with `clock set`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always `" + ntpID + "`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"timezone": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(client.DefaultTimezone),
				Description: "The timezone as `<region> <zone>` in lower case, as `clock timezone` takes it: `us pacific`, `europe cet`, " +
					"`australia est`, `gmt gmt-08`, ... (`clock timezone ?` on the switch lists them). Defaults to `" + client.DefaultTimezone + "`.",
				Validators: []validator.String{
					stringvalidator.OneOf(client.TimezoneNames()...),
				},
			},
			"summer_time": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether the clock follows summer time (`clock summer-time`). Defaults to false.",
			},
			"servers": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
				Description: "The NTP servers, as IPv4 or IPv6 addresses or host names (a name needs `ip dns server-address`). " +
					"Options after a server already on the switch (`key`, `version`, ...) are kept. Defaults to none.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(ntpServerRe, "must be an IP address or a host name")),
				},
			},
		},
	}
}

func (r *ntpResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

func (r *ntpResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), ntpID)...)
}

func readNTP(ctx context.Context, cl *session) (client.NTPConfig, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return client.NTPConfig{}, err
	}
	if !client.ConfigComplete(output) {
		return client.NTPConfig{}, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	return client.ParseRunningConfigNTP(output)
}

func ntpEqual(a, b client.NTPConfig) bool {
	as, bs := slices.Clone(a.Servers), slices.Clone(b.Servers)
	slices.Sort(as)
	slices.Sort(bs)
	return a.Timezone == b.Timezone && a.SummerTime == b.SummerTime && slices.Equal(as, bs)
}

// setNTP moves the switch to desired and reads back.
func (r *ntpResource) setNTP(ctx context.Context, desired client.NTPConfig) error {
	return useSwitch(ctx, r.cfg, func(cl *session) error {
		current, err := readNTP(ctx, cl)
		if err != nil {
			return err
		}
		if cfg := client.BuildNTPConfig(current, desired); cfg != "" {
			if err := cl.SendConfig(ctx, cfg); err != nil {
				return err
			}
		}
		got, err := readNTP(ctx, cl)
		if err != nil {
			return err
		}
		if !ntpEqual(got, desired) {
			return fmt.Errorf("fastiron: NTP reads back as timezone %q, summer time %v, servers %v after setting %q, %v, %v",
				got.Timezone, got.SummerTime, got.Servers, desired.Timezone, desired.SummerTime, desired.Servers)
		}
		return nil
	})
}

func (r *ntpResource) write(ctx context.Context, m *ntpModel) error {
	var servers []string
	if d := m.Servers.ElementsAs(ctx, &servers, false); d.HasError() {
		return fmt.Errorf("fastiron: reading servers: %v", d)
	}
	slices.Sort(servers)
	desired := client.NTPConfig{Timezone: m.Timezone.ValueString(), SummerTime: m.SummerTime.ValueBool(), Servers: servers}
	if err := r.setNTP(ctx, desired); err != nil {
		return err
	}
	m.ID = types.StringValue(ntpID)
	return nil
}

func (r *ntpResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m ntpModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting NTP", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *ntpResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m ntpModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting NTP", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *ntpResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	var got client.NTPConfig
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		got, err = readNTP(ctx, cl)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading NTP", err.Error())
		return
	}
	servers, d := types.SetValueFrom(ctx, types.StringType, append([]string{}, got.Servers...))
	resp.Diagnostics.Append(d...)
	m := ntpModel{
		ID:         types.StringValue(ntpID),
		Timezone:   types.StringValue(got.Timezone),
		SummerTime: types.BoolValue(got.SummerTime),
		Servers:    servers,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete puts the firmware defaults back.
func (r *ntpResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if err := r.setNTP(ctx, client.NTPConfig{Timezone: client.DefaultTimezone}); err != nil {
		resp.Diagnostics.AddError("Error resetting NTP", err.Error())
	}
}
