resource "fastiron_vlan" "mgmt" {
  vlan_id = 30
  name    = "MGMT"

  tagged_ports   = ["1/3/1", "1/3/2"]
  untagged_ports = ["1/1/12"]
}

# Referencing the VLAN makes Terraform create it first.
resource "fastiron_management_vlan" "this" {
  vlan_id = fastiron_vlan.mgmt.vlan_id
}
