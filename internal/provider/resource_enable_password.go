package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

// enablePasswordID is the id of the singleton.
const enablePasswordID = "super_user"

var (
	_ resource.ResourceWithConfigure   = (*enablePasswordResource)(nil)
	_ resource.ResourceWithImportState = (*enablePasswordResource)(nil)
)

type enablePasswordResource struct {
	cfg *Config
}

type enablePasswordModel struct {
	ID           types.String `tfsdk:"id"`
	PasswordHash types.String `tfsdk:"password_hash"`
}

// NewEnablePasswordResource returns the fastiron_enable_password resource.
func NewEnablePasswordResource() resource.Resource {
	return &enablePasswordResource{}
}

func (r *enablePasswordResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_enable_password"
}

func (r *enablePasswordResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Sets the super-user enable password (`enable super-user-password`), the password `enable` asks for. " +
			"Without one, any user reaches privileged exec with `enable`, whatever the privilege of `fastiron_user`. " +
			"It is a singleton; destroying it removes the password (`no enable super-user-password`).\n\n" +
			"**The provider needs this password too** whenever its login lands in user exec (`>`): " +
			"set the provider's `enable_password` (or `FASTIRON_ENABLE_PASSWORD`) to the password first. " +
			"The provider refuses to set a hash its own `enable_password` does not match, so it cannot lock itself out. " +
			"To change the password, set `enable_password` to the new one and the provider's `previous_enable_password` to the old one for that apply.\n\n" +
			"The switch prints only `.....` for the password, so the provider can tell whether one is set but not which: " +
			"a password changed or removed by hand is noticed only when it is removed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always `" + enablePasswordID + "`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"password_hash": schema.StringAttribute{
				Required:  true,
				Sensitive: true,
				Description: "The password as an MD5-crypt hash (`$1$salt$...`), such as `openssl passwd -1` makes; sent as " +
					"`enable super-user-password 8 <hash>`. It must match the provider's `enable_password`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(client.PasswordHashRe, "must be an MD5-crypt hash such as `openssl passwd -1` makes"),
				},
			},
		},
	}
}

func (r *enablePasswordResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

// ImportState adopts the password the switch has. Its hash cannot be
// read, so the next apply sends the configured one.
func (r *enablePasswordResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), enablePasswordID)...)
}

func readEnablePassword(ctx context.Context, cl *session) (bool, error) {
	output, err := cl.Show(ctx, "show running-config")
	if err != nil {
		return false, err
	}
	if !client.ConfigComplete(output) {
		return false, fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
	}
	return client.ParseRunningConfigEnablePassword(output)
}

// set sends the hash and checks a password is then set. It refuses a
// hash the provider's own enable password does not match: the next
// session would fail at "enable".
func (r *enablePasswordResource) set(ctx context.Context, hash string) error {
	if !client.MD5CryptMatches(r.cfg.EnablePassword, hash) {
		return fmt.Errorf("fastiron: password_hash is not a hash of the provider's enable_password; " +
			"set enable_password (or FASTIRON_ENABLE_PASSWORD) to the new password first, or the provider would lock itself out of privileged exec")
	}
	return useSwitch(ctx, r.cfg, func(cl *session) error {
		if err := cl.SendConfig(ctx, client.BuildEnablePasswordConfig(hash)); err != nil {
			return err
		}
		ok, err := readEnablePassword(ctx, cl)
		if err == nil && !ok {
			err = fmt.Errorf("fastiron: no enable super-user-password line after setting it")
		}
		return err
	})
}

func (r *enablePasswordResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m enablePasswordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.set(ctx, m.PasswordHash.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error setting the enable password", err.Error())
		return
	}
	m.ID = types.StringValue(enablePasswordID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *enablePasswordResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m enablePasswordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.set(ctx, m.PasswordHash.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error setting the enable password", err.Error())
		return
	}
	m.ID = types.StringValue(enablePasswordID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Read keeps the state while a password is set, and removes the
// resource when none is.
func (r *enablePasswordResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m enablePasswordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var ok bool
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		ok, err = readEnablePassword(ctx, cl)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading the enable password", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	m.ID = types.StringValue(enablePasswordID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *enablePasswordResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		ok, err := readEnablePassword(ctx, cl)
		if err != nil || !ok {
			return err
		}
		if err := cl.SendConfig(ctx, client.BuildEnablePasswordDelete()); err != nil {
			return err
		}
		if ok, err = readEnablePassword(ctx, cl); err == nil && ok {
			err = fmt.Errorf("fastiron: enable super-user-password still set after removing it")
		}
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error removing the enable password", err.Error())
	}
}
