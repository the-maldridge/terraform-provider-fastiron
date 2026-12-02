package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

var _ datasource.DataSourceWithConfigure = (*versionDataSource)(nil)

type versionDataSource struct {
	cfg *Config
}

type versionModel struct {
	ID              types.String `tfsdk:"id"`
	Version         types.String `tfsdk:"version"`
	ImageLabel      types.String `tfsdk:"image_label"`
	BuildDate       types.String `tfsdk:"build_date"`
	BootCode        types.String `tfsdk:"boot_code"`
	Model           types.String `tfsdk:"model"`
	Serial          types.String `tfsdk:"serial"`
	SoftwarePackage types.String `tfsdk:"software_package"`
	License         types.String `tfsdk:"license"`
}

// NewVersionDataSource returns the fastiron_version data source.
func NewVersionDataSource() datasource.DataSource {
	return &versionDataSource{}
}

func (d *versionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_version"
}

func (d *versionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Provides the software version and hardware identity the switch reports in `show version`. " +
			"In a stack, the values are those of the first unit that reports them.",
		Attributes: map[string]schema.Attribute{
			"id":               computed("The software version; identical to version."),
			"version":          computed("The software release, such as `08.0.95rT211`."),
			"image_label":      computed("The image the release was built from, such as `SPS08095r`."),
			"build_date":       computed("When the running image was compiled, such as `Jan 16 2025 at 22:42:45`."),
			"boot_code":        computed("The boot code version, such as `10.1.27T225`."),
			"model":            computed("The chassis model, such as `ICX7150-C12-POE`."),
			"serial":           computed("The serial number of the first module."),
			"software_package": computed("The software package, such as `BASE_SOFT_PACKAGE` for a layer 2 image."),
			"license":          computed("The current license, such as `2X10GR`."),
		},
	}
}

func (d *versionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

func (d *versionDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	var ver client.Version
	err := useSwitch(ctx, d.cfg, func(cl *session) error {
		output, err := cl.Show(ctx, "show version")
		if err != nil {
			return err
		}
		ver, err = client.ParseVersion(output)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading switch version", err.Error())
		return
	}
	m := versionModel{
		ID:              types.StringValue(ver.Version),
		Version:         types.StringValue(ver.Version),
		ImageLabel:      types.StringValue(ver.ImageLabel),
		BuildDate:       types.StringValue(ver.BuildDate),
		BootCode:        types.StringValue(ver.BootCode),
		Model:           types.StringValue(ver.Model),
		Serial:          types.StringValue(ver.Serial),
		SoftwarePackage: types.StringValue(ver.SoftwarePackage),
		License:         types.StringValue(ver.License),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
