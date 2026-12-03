package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

var _ resource.ResourceWithConfigure = (*snmpCommunityResource)(nil)

type snmpCommunityResource struct {
	cfg *Config
}

type snmpCommunityModel struct {
	ID        types.String `tfsdk:"id"`
	Community types.String `tfsdk:"community"`
	Access    types.String `tfsdk:"access"`
}

// NewSNMPCommunityResource returns the fastiron_snmp_community resource.
func NewSNMPCommunityResource() resource.Resource {
	return &snmpCommunityResource{}
}

func (r *snmpCommunityResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_snmp_community"
}

func (r *snmpCommunityResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Adds an SNMP community (`snmp-server community NAME ro|rw`). SNMP v1/v2c sends the community in the clear: " +
			"prefer `ro`, and reach the switch only from a management network.\n\n" +
			"The switch prints every community masked (`snmp-server community ..... ro`), so the provider can only check that some " +
			"community with this access exists: a community removed or added by hand goes unnoticed while another with the same access " +
			"remains, and communities cannot be imported. The community is in the state in the clear, like every sensitive value. " +
			"The same string with `ro` and `rw` is two separate communities.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A random id; the community itself is never used as the id.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"community": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The community string: 1 to 32 letters, digits or `_ . @ # % + = : , / -`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(client.SNMPCommunityRe, "must be 1 to 32 letters, digits or _ . @ # % + = : , / -"),
				},
			},
			"access": schema.StringAttribute{
				Required:    true,
				Description: "`ro` (read-only) or `rw` (read-write).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(client.SNMPAccess...),
				},
			},
		},
	}
}

func (r *snmpCommunityResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

func readSNMPCommunities(ctx context.Context, cl *session) (map[string]int, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return nil, err
	}
	if !client.ConfigComplete(output) {
		return nil, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	return client.ParseRunningConfigSNMPCommunities(output)
}

// scrub takes the community out of an error, which may quote the line
// the switch refused.
func scrub(err error, community string) error {
	if err == nil || community == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), community, "<redacted>"))
}

func (r *snmpCommunityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m snmpCommunityModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	community, access := m.Community.ValueString(), m.Access.ValueString()
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		if err := cl.SendConfig(ctx, client.BuildSNMPCommunity(community, access)); err != nil {
			return err
		}
		counts, err := readSNMPCommunities(ctx, cl)
		if err == nil && counts[access] == 0 {
			err = fmt.Errorf("fastiron: no snmp-server community line with %s after adding one", access)
		}
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error adding the SNMP community", scrub(err, community).Error())
		return
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		resp.Diagnostics.AddError("Error making an id", err.Error())
		return
	}
	m.ID = types.StringValue(hex.EncodeToString(b))
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Update is never called: both settings require replacement.
func (r *snmpCommunityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Unexpected update", "fastiron_snmp_community has no settings that change in place")
}

// Read removes the resource when no community with its access is left.
func (r *snmpCommunityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m snmpCommunityModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var counts map[string]int
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		counts, err = readSNMPCommunities(ctx, cl)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading SNMP communities", err.Error())
		return
	}
	if counts[m.Access.ValueString()] == 0 {
		resp.State.RemoveResource(ctx)
	}
}

func (r *snmpCommunityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m snmpCommunityModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	community, access := m.Community.ValueString(), m.Access.ValueString()
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		before, err := readSNMPCommunities(ctx, cl)
		if err != nil || before[access] == 0 {
			return err
		}
		if err := cl.SendConfig(ctx, client.BuildSNMPCommunityDelete(community, access)); err != nil {
			return err
		}
		after, err := readSNMPCommunities(ctx, cl)
		if err == nil && after[access] >= before[access] {
			err = fmt.Errorf("fastiron: the %s community is still on the switch after removing it (was it changed by hand?)", access)
		}
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error removing the SNMP community", scrub(err, community).Error())
	}
}
