package provider

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

var _ datasource.DataSourceWithConfigure = (*interfacesDataSource)(nil)

type interfacesDataSource struct {
	cfg *Config
}

type interfacesModel struct {
	ID    types.String      `tfsdk:"id"`
	Ports []portStatusModel `tfsdk:"ports"`
	LAGs  []lagStatusModel  `tfsdk:"lags"`
}

type portStatusModel struct {
	Port     types.String `tfsdk:"port"`
	Name     types.String `tfsdk:"name"`
	Enabled  types.Bool   `tfsdk:"enabled"`
	Link     types.String `tfsdk:"link"`
	Up       types.Bool   `tfsdk:"up"`
	Speed    types.String `tfsdk:"speed"`
	Duplex   types.String `tfsdk:"duplex"`
	STPState types.String `tfsdk:"stp_state"`
	Tagged   types.Bool   `tfsdk:"tagged"`
	PVID     types.Int64  `tfsdk:"pvid"`
	MAC      types.String `tfsdk:"mac"`
	LAGID    types.Int64  `tfsdk:"lag_id"`
}

type lagStatusModel struct {
	Name  types.String `tfsdk:"name"`
	ID    types.Int64  `tfsdk:"lag_id"`
	Type  types.String `tfsdk:"type"`
	Ports []string     `tfsdk:"ports"`
}

// NewInterfacesDataSource returns the fastiron_interfaces data source.
func NewInterfacesDataSource() datasource.DataSource {
	return &interfacesDataSource{}
}

func (d *interfacesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_interfaces"
}

func (d *interfacesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Lists every data port of the switch (`show interfaces brief`) and every LAG, so a configuration can iterate over them, " +
			"for example to give each port a `fastiron_interface`. The management port is left out. " +
			"Link state and speed are read when Terraform reads the data source and change as cables do: " +
			"use them for reports and conditions, not as values a resource must keep.",
		Attributes: map[string]schema.Attribute{
			"id": str("Always `interfaces`."),
			"ports": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The data ports in port order.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"port":      str("The port, `unit/slot/port`."),
					"name":      str("The port name (`port-name`), from the running config so it is never cut short; empty for none."),
					"enabled":   schema.BoolAttribute{Computed: true, Description: "False when the port is disabled (`disable`)."},
					"link":      str("The link column as the switch prints it: `Up`, `Down`, `Disable`, ..."),
					"up":        schema.BoolAttribute{Computed: true, Description: "Whether the link is up."},
					"speed":     str("The speed, such as `10G` or `1G`; null when the link is down."),
					"duplex":    str("`Full` or `Half`; null when the link is down."),
					"stp_state": str("The spanning-tree state of the port, such as `Forward`, `Blocking` or `None`."),
					"tagged":    schema.BoolAttribute{Computed: true, Description: "Whether the port is a tagged member of some VLAN."},
					"pvid":      schema.Int64Attribute{Computed: true, Description: "The port's untagged VLAN; null for none."},
					"mac":       str("The port's MAC address, such as `d4c1.9e8c.10a3`."),
					"lag_id":    schema.Int64Attribute{Computed: true, Description: "The id of the LAG the port is in; null for none."},
				}},
			},
			"lags": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The LAGs in id order.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name":   str("The LAG name."),
					"lag_id": schema.Int64Attribute{Computed: true, Description: "The LAG id."},
					"type":   str("`static` or `dynamic`."),
					"ports":  schema.ListAttribute{ElementType: types.StringType, Computed: true, Description: "The member ports in port order."},
				}},
			},
		},
	}
}

func (d *interfacesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.cfg = providerConfig(req.ProviderData, &resp.Diagnostics)
}

func (d *interfacesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	var (
		status []client.PortStatus
		ifaces map[string]client.InterfaceConfig
		lags   map[string]client.LAGConfig
	)
	err := useSwitch(ctx, d.cfg, func(cl *session) error {
		output, err := cl.Show(ctx, "show interfaces brief")
		if err != nil {
			return err
		}
		if status, err = client.ParseShowInterfacesBrief(output); err != nil {
			return err
		}
		rc, err := cl.Show(ctx, "show running-config")
		if err != nil {
			return err
		}
		if !client.ConfigComplete(rc) {
			return fmt.Errorf("fastiron: show running-config output is incomplete (no closing end)")
		}
		if ifaces, err = client.ParseRunningConfigInterfaces(rc); err != nil {
			return err
		}
		lags, err = client.ParseRunningConfigLAGs(rc)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading interfaces", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, interfacesState(status, ifaces, lags))...)
}

func interfacesState(status []client.PortStatus, ifaces map[string]client.InterfaceConfig, lags map[string]client.LAGConfig) *interfacesModel {
	inLAG := map[string]int{}
	m := &interfacesModel{ID: types.StringValue("interfaces"), Ports: []portStatusModel{}, LAGs: []lagStatusModel{}}
	sorted := make([]client.LAGConfig, 0, len(lags))
	for _, l := range lags {
		sorted = append(sorted, l)
	}
	slices.SortFunc(sorted, func(a, b client.LAGConfig) int { return a.ID - b.ID })
	for _, l := range sorted {
		ports := append([]string{}, l.Ports...)
		client.SortPorts(ports)
		for _, p := range ports {
			inLAG[p] = l.ID
		}
		m.LAGs = append(m.LAGs, lagStatusModel{Name: types.StringValue(l.Name), ID: types.Int64Value(int64(l.ID)), Type: types.StringValue(l.Type), Ports: ports})
	}
	orNull := func(s string) types.String {
		if s == "" {
			return types.StringNull()
		}
		return types.StringValue(s)
	}
	ports := make([]string, len(status))
	byPort := make(map[string]client.PortStatus, len(status))
	for i, s := range status {
		ports[i], byPort[s.Port] = s.Port, s
	}
	client.SortPorts(ports)
	for _, p := range ports {
		s, c := byPort[p], ifaces[p]
		pm := portStatusModel{
			Port: types.StringValue(p), Name: types.StringValue(c.Name), Enabled: types.BoolValue(!c.Disabled),
			Link: types.StringValue(s.Link), Up: types.BoolValue(s.Link == "Up"),
			Speed: orNull(s.Speed), Duplex: orNull(s.Duplex), STPState: types.StringValue(s.STPState),
			Tagged: types.BoolValue(s.Tagged), PVID: types.Int64Null(), MAC: types.StringValue(s.MAC), LAGID: types.Int64Null(),
		}
		if s.PVID > 0 {
			pm.PVID = types.Int64Value(int64(s.PVID))
		}
		if id, ok := inLAG[p]; ok {
			pm.LAGID = types.Int64Value(int64(id))
		}
		m.Ports = append(m.Ports, pm)
	}
	return m
}
