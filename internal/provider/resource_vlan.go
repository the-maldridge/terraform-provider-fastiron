package provider

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

var (
	_ resource.ResourceWithConfigure      = (*vlanResource)(nil)
	_ resource.ResourceWithImportState    = (*vlanResource)(nil)
	_ resource.ResourceWithValidateConfig = (*vlanResource)(nil)
)

type vlanResource struct {
	cfg *Config
}

type vlanModel struct {
	ID            types.String `tfsdk:"id"`
	VLANID        types.Int64  `tfsdk:"vlan_id"`
	Name          types.String `tfsdk:"name"`
	TaggedPorts   types.Set    `tfsdk:"tagged_ports"`
	UntaggedPorts types.Set    `tfsdk:"untagged_ports"`
	TaggedLAGs    types.Set    `tfsdk:"tagged_lags"`
	UntaggedLAGs  types.Set    `tfsdk:"untagged_lags"`
}

// NewVLANResource returns the fastiron_vlan resource.
func NewVLANResource() resource.Resource {
	return &vlanResource{}
}

// vlanNameRe is a VLAN name as this provider accepts it: no whitespace,
// because the running config prints the name unquoted and a space would
// be read back as part of the "by port" that follows.
var vlanNameRe = regexp.MustCompile(`^\S{1,32}$`)

// validateVLANName checks a VLAN name. The 32 character limit is
// FastIron's documented one, not a measured one.
func validateVLANName(name string) error {
	if !vlanNameRe.MatchString(name) {
		return fmt.Errorf("must be 1 to 32 characters without whitespace")
	}
	return nil
}

func (r *vlanResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vlan"
}

func (r *vlanResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a port-based VLAN and its member ports. " +
			"VLAN 1, the default VLAN, cannot be deleted: destroying it only removes it from state, and its untagged ports are implicit (every port that is untagged nowhere else), so `untagged_ports` must be empty for it. " +
			"FastIron refuses to make a port untagged in a second VLAN, so when `untagged_ports` takes a port that is untagged in another VLAN, " +
			"the provider first removes it from that VLAN; the other VLAN's own resource then finds nothing left to remove. " +
			"Creating a VLAN that already exists adopts it and changes only what differs.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The VLAN identifier, as a string.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"vlan_id": schema.Int64Attribute{
				Required:    true,
				Description: "The VLAN identifier, 1 to 4095.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
				Validators: []validator.Int64{
					int64validator.Between(1, client.MaxVLAN),
				},
			},
			"name": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The VLAN name, 1 to 32 characters without whitespace. " +
					"When unset the name is left as it is on the switch; a name cannot be removed once set.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					stringFunc{desc: "must be 1 to 32 characters without whitespace", check: validateVLANName},
				},
			},
			"tagged_ports": portSetAttribute("The tagged member ports of the VLAN, as `unit/slot/port` such as `1/1/12`. A port may be tagged in many VLANs."),
			"untagged_ports": portSetAttribute("The untagged member ports of the VLAN, as `unit/slot/port` such as `1/1/4`. A port is untagged in at most one VLAN. " +
				"A port that joins a LAG leaves this set: the switch moves its membership to the LAG."),
			"tagged_lags":   lagSetAttribute("The ids of the LAGs tagged in the VLAN (`tagged lag N`), as `fastiron_lag`'s `lag_id`."),
			"untagged_lags": lagSetAttribute("The ids of the LAGs untagged in the VLAN (`untagged lag N`). A LAG is untagged in at most one VLAN."),
		},
	}
}

func (r *vlanResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

func (r *vlanResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ValidateConfig rejects a port that is both tagged and untagged in the
// VLAN, and untagged ports on the default VLAN, whose untagged members
// are implicit and never listed by the switch.
func (r *vlanResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m vlanModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if m.TaggedPorts.IsUnknown() || m.UntaggedPorts.IsUnknown() {
		return
	}
	tagged := portRefs(ctx, m.TaggedPorts, &resp.Diagnostics)
	untagged := portRefs(ctx, m.UntaggedPorts, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in := make(map[string]bool, len(tagged))
	for _, p := range tagged {
		in[p] = true
	}
	var both []string
	for _, p := range untagged {
		if in[p] {
			both = append(both, p)
		}
	}
	if len(both) > 0 {
		resp.Diagnostics.AddAttributeError(path.Root("untagged_ports"), "Port both tagged and untagged",
			fmt.Sprintf("%s cannot be tagged and untagged in the same VLAN", strings.Join(both, ", ")))
	}
	if !m.TaggedLAGs.IsUnknown() && !m.UntaggedLAGs.IsUnknown() {
		taggedLAGs := lagIDs(ctx, m.TaggedLAGs, &resp.Diagnostics)
		untaggedLAGs := lagIDs(ctx, m.UntaggedLAGs, &resp.Diagnostics)
		for _, id := range untaggedLAGs {
			if slices.Contains(taggedLAGs, id) {
				resp.Diagnostics.AddAttributeError(path.Root("untagged_lags"), "LAG both tagged and untagged",
					fmt.Sprintf("LAG %d cannot be tagged and untagged in the same VLAN", id))
			}
		}
		if !m.VLANID.IsUnknown() && m.VLANID.ValueInt64() == client.DefaultVLAN && len(untaggedLAGs) > 0 {
			resp.Diagnostics.AddAttributeError(path.Root("untagged_lags"), "Untagged LAGs on the default VLAN",
				"As with ports, the untagged members of VLAN 1 are implicit. Leave untagged_lags empty.")
		}
	}
	if !m.VLANID.IsUnknown() && m.VLANID.ValueInt64() == client.DefaultVLAN && len(untagged) > 0 {
		resp.Diagnostics.AddAttributeError(path.Root("untagged_ports"), "Untagged ports on the default VLAN",
			"The untagged ports of VLAN 1 are implicit: every port that is untagged in no other VLAN. Leave untagged_ports empty; "+
				"a port returns to VLAN 1 when it is removed from the VLAN it is untagged in.")
	}
}

func lagSetAttribute(desc string) schema.SetAttribute {
	return schema.SetAttribute{
		ElementType: types.Int64Type,
		Optional:    true,
		Computed:    true,
		Default:     setdefault.StaticValue(types.SetValueMust(types.Int64Type, []attr.Value{})),
		Description: desc + " When a LAG gets its first ports, the switch moves their VLAN membership to the LAG.",
		Validators: []validator.Set{
			setvalidator.ValueInt64sAre(int64validator.AtLeast(1)),
		},
	}
}

// lagIDs returns the sorted LAG ids in s, nil for none.
func lagIDs(ctx context.Context, s types.Set, diags *diag.Diagnostics) []int {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	var raw []int64
	diags.Append(s.ElementsAs(ctx, &raw, false)...)
	var ids []int
	for _, v := range raw {
		ids = append(ids, int(v))
	}
	sort.Ints(ids)
	return ids
}

// setOfInts returns ids as a set of Int64.
func setOfInts(ctx context.Context, ids []int, diags *diag.Diagnostics) types.Set {
	vals := make([]int64, len(ids))
	for i, id := range ids {
		vals[i] = int64(id)
	}
	set, d := types.SetValueFrom(ctx, types.Int64Type, vals)
	diags.Append(d...)
	return set
}

// portRefs returns the canonical port references in s. The values
// already passed validatePort, so parsing cannot fail.
func portRefs(ctx context.Context, s types.Set, diags *diag.Diagnostics) []string {
	raw := stringsFromSet(ctx, s, diags)
	refs := make([]string, 0, len(raw))
	for _, v := range raw {
		if ref, err := client.ParsePortRef(v); err == nil {
			refs = append(refs, ref)
		}
	}
	client.SortPorts(refs)
	return refs
}

// readVLANs fetches the VLAN blocks of the running configuration.
func readVLANs(ctx context.Context, cl *session) (map[int]client.VLANConfig, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return nil, err
	}
	if !client.ConfigComplete(output) {
		return nil, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	return client.ParseRunningConfigVLANs(output)
}

// write moves the VLAN to the planned configuration, whether or not it
// exists yet, then reads the running config back to check it took.
func (r *vlanResource) write(ctx context.Context, m *vlanModel, diags *diag.Diagnostics) {
	id := int(m.VLANID.ValueInt64())
	desired := client.VLANConfig{
		ID:           id,
		Tagged:       portRefs(ctx, m.TaggedPorts, diags),
		Untagged:     portRefs(ctx, m.UntaggedPorts, diags),
		TaggedLAGs:   lagIDs(ctx, m.TaggedLAGs, diags),
		UntaggedLAGs: lagIDs(ctx, m.UntaggedLAGs, diags),
	}
	if !m.Name.IsUnknown() {
		desired.Name = m.Name.ValueString()
	}
	if diags.HasError() {
		return
	}
	var after client.VLANConfig
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		vlans, err := readVLANs(ctx, cl)
		if err != nil {
			return err
		}
		var current *client.VLANConfig
		if v, ok := vlans[id]; ok {
			current = &v
		}
		block, err := client.BuildVLANConfig(current, desired, vlans)
		if err != nil {
			return err
		}
		if block != "" {
			if err := cl.SendConfig(ctx, block); err != nil {
				return err
			}
		}
		vlans, err = readVLANs(ctx, cl)
		if err != nil {
			return err
		}
		v, ok := vlans[id]
		if !ok {
			return fmt.Errorf("fastiron: vlan %d is not in the running config after it was configured", id)
		}
		after = v
		return checkVLAN(desired, after)
	})
	if err != nil {
		diags.AddError("Error configuring VLAN", err.Error())
		return
	}
	m.ID = types.StringValue(strconv.Itoa(id))
	m.Name = types.StringValue(after.Name)
}

// checkVLAN compares the running config's VLAN with what was asked for,
// so a command the switch accepted without effect is an error and not a
// state that claims success.
func checkVLAN(desired, got client.VLANConfig) error {
	var problems []string
	if desired.Name != "" && got.Name != desired.Name {
		problems = append(problems, fmt.Sprintf("name is %q, want %q", got.Name, desired.Name))
	}
	for _, c := range []struct {
		kind      string
		got, want []string
	}{
		{"tagged", got.Tagged, desired.Tagged},
		{"untagged", got.Untagged, desired.Untagged},
	} {
		add, remove := client.PortDiff(c.got, c.want)
		if len(add) > 0 {
			problems = append(problems, fmt.Sprintf("%s ports missing: %s", c.kind, strings.Join(add, ", ")))
		}
		if len(remove) > 0 {
			problems = append(problems, fmt.Sprintf("%s ports unexpected: %s", c.kind, strings.Join(remove, ", ")))
		}
	}
	for _, c := range []struct {
		kind      string
		got, want []int
	}{
		{"tagged", got.TaggedLAGs, desired.TaggedLAGs},
		{"untagged", got.UntaggedLAGs, desired.UntaggedLAGs},
	} {
		add, remove := client.IntDiff(c.got, c.want)
		if len(add) > 0 {
			problems = append(problems, fmt.Sprintf("%s LAGs missing: %v", c.kind, add))
		}
		if len(remove) > 0 {
			problems = append(problems, fmt.Sprintf("%s LAGs unexpected: %v", c.kind, remove))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("fastiron: vlan %d does not match after configuring: %s", desired.ID, strings.Join(problems, "; "))
	}
	return nil
}

func (r *vlanResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m vlanModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &m, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *vlanResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m vlanModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &m, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *vlanResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m vlanModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(m.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid resource id",
			fmt.Sprintf("resource id %q is not a VLAN id: %s", m.ID.ValueString(), err))
		return
	}
	var vlans map[int]client.VLANConfig
	err = useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		vlans, err = readVLANs(ctx, cl)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading VLAN", err.Error())
		return
	}
	vlan, ok := vlans[id]
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	m = vlanModel{
		ID:            types.StringValue(strconv.Itoa(id)),
		VLANID:        types.Int64Value(int64(id)),
		Name:          types.StringValue(vlan.Name),
		TaggedPorts:   setOfStrings(ctx, portType{}, vlan.Tagged, &resp.Diagnostics),
		UntaggedPorts: setOfStrings(ctx, portType{}, vlan.Untagged, &resp.Diagnostics),
		TaggedLAGs:    setOfInts(ctx, vlan.TaggedLAGs, &resp.Diagnostics),
		UntaggedLAGs:  setOfInts(ctx, vlan.UntaggedLAGs, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *vlanResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m vlanModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(m.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid resource id",
			fmt.Sprintf("resource id %q is not a VLAN id: %s", m.ID.ValueString(), err))
		return
	}
	if id == client.DefaultVLAN {
		resp.Diagnostics.AddWarning("Default VLAN not deleted",
			"VLAN 1 is the switch's default VLAN and cannot be deleted. It has been removed from Terraform state and left unchanged on the switch.")
		return
	}
	err = useSwitch(ctx, r.cfg, func(cl *session) error {
		vlans, err := readVLANs(ctx, cl)
		if err != nil {
			return err
		}
		if _, ok := vlans[id]; !ok {
			return nil
		}
		if err := cl.SendConfig(ctx, client.BuildVLANDelete(id)); err != nil {
			return err
		}
		after, err := readVLANs(ctx, cl)
		if err != nil {
			return err
		}
		if _, still := after[id]; still {
			return fmt.Errorf("fastiron: vlan %d still present after no vlan %d", id, id)
		}
		return nil
	})
	if err != nil {
		resp.Diagnostics.AddError("Error removing VLAN", err.Error())
	}
}
