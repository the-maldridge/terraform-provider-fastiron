package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = (*userResource)(nil)
	_ resource.ResourceWithImportState = (*userResource)(nil)
)

type userResource struct {
	cfg *Config
}

type userModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	PasswordHash types.String `tfsdk:"password_hash"`
	Privilege    types.Int64  `tfsdk:"privilege"`
}

// NewUserResource returns the fastiron_user resource.
func NewUserResource() resource.Resource {
	return &userResource{}
}

func (r *userResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (r *userResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	privs := make([]int64, len(client.Privileges))
	for i, p := range client.Privileges {
		privs[i] = int64(p)
	}
	resp.Schema = schema.Schema{
		Description: "Manages a local user account (`username`). Creating the resource for a user that exists adopts it. " +
			"The password is given as its MD5-crypt hash, which the switch stores as it is and lists in `show users`, so a changed password shows as drift. " +
			"The resource refuses to remove the user the provider logs in as. " +
			"Changing that user's password makes the provider's own `password` wrong for the next run.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The user name.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The user name: 1 to 31 letters, digits, `_`, `.`, `@` or `-`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(client.UserNameRe, "must be 1 to 31 letters, digits, '_', '.', '@' or '-'"),
				},
			},
			"password_hash": schema.StringAttribute{
				Required:  true,
				Sensitive: true,
				Description: "The password's MD5-crypt hash, `$1$salt$hash`, as `openssl passwd -1` makes it " +
					"(sent as `password 8 <hash>`). Anyone who reads the state or `show users` can attack it offline: use a long random password.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(client.PasswordHashRe, "must be an MD5-crypt hash, $1$salt$hash"),
				},
			},
			"privilege": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				Default:  int64default.StaticInt64(0),
				Description: "The privilege level: 0 read-write, 4 port-config, 5 read-only, 6 cloud-user, 7 no-syslog-read. Defaults to 0. " +
					"Without an enable password (`enable super-user-password`, see `fastiron_enable_password`), any user reaches privileged exec with `enable`, whatever its level.",
				Validators: []validator.Int64{
					int64validator.OneOf(privs...),
				},
			},
		},
	}
}

func (r *userResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

// ImportState takes the user name as the id.
func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !client.UserNameRe.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("%q is not a user name this provider manages", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}

func readUsers(ctx context.Context, cl *session) (map[string]client.User, error) {
	output, err := cl.Show(ctx, "show users")
	if err != nil {
		return nil, err
	}
	return client.ParseShowUsers(output)
}

// setUser creates or changes the user and reads it back.
func (r *userResource) setUser(ctx context.Context, desired client.User) error {
	return useSwitch(ctx, r.cfg, func(cl *session) error {
		users, err := readUsers(ctx, cl)
		if err != nil {
			return err
		}
		if users[desired.Name] != desired {
			if err := cl.SendConfig(ctx, client.BuildUserConfig(desired)); err != nil {
				return err
			}
		}
		users, err = readUsers(ctx, cl)
		if err != nil {
			return err
		}
		got, ok := users[desired.Name]
		switch {
		case !ok:
			return fmt.Errorf("fastiron: user %s is missing after creating it", desired.Name)
		case got.PasswordHash != desired.PasswordHash:
			// The hash is not quoted: it is sensitive.
			return fmt.Errorf("fastiron: user %s does not have the password hash that was set", desired.Name)
		case got.Privilege != desired.Privilege:
			return fmt.Errorf("fastiron: user %s has privilege %d after setting %d", desired.Name, got.Privilege, desired.Privilege)
		}
		return nil
	})
}

func (r *userResource) write(ctx context.Context, m *userModel) error {
	u := client.User{Name: m.Name.ValueString(), PasswordHash: m.PasswordHash.ValueString(), Privilege: int(m.Privilege.ValueInt64())}
	if err := r.setUser(ctx, u); err != nil {
		return err
	}
	m.ID = types.StringValue(u.Name)
	return nil
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m userModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting user", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m userModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		resp.Diagnostics.AddError("Error setting user", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var users map[string]client.User
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		var err error
		users, err = readUsers(ctx, cl)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading user", err.Error())
		return
	}
	u, ok := users[m.Name.ValueString()]
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	m.ID = types.StringValue(u.Name)
	m.PasswordHash = types.StringValue(u.PasswordHash)
	m.Privilege = types.Int64Value(int64(u.Privilege))
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// Delete removes the user, but never the one the provider logs in as.
func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := m.Name.ValueString()
	if r.cfg != nil && name == r.cfg.Username {
		resp.Diagnostics.AddError("Refusing to remove the provider's own user",
			fmt.Sprintf("The provider logs in as %s; removing it would lock the provider out. "+
				"To stop managing it, use `terraform state rm`.", name))
		return
	}
	err := useSwitch(ctx, r.cfg, func(cl *session) error {
		users, err := readUsers(ctx, cl)
		if err != nil {
			return err
		}
		if _, ok := users[name]; !ok {
			return nil
		}
		if err := cl.SendConfig(ctx, client.BuildUserDeleteConfig(name)); err != nil {
			return err
		}
		users, err = readUsers(ctx, cl)
		if err != nil {
			return err
		}
		if _, ok := users[name]; ok {
			return fmt.Errorf("fastiron: user %s is still there after removing it", name)
		}
		return nil
	})
	if err != nil {
		resp.Diagnostics.AddError("Error removing user", err.Error())
	}
}
