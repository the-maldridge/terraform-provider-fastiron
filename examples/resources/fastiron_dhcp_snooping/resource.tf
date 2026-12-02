resource "fastiron_dhcp_snooping" "this" {
  vlans = [
    fastiron_vlan.lan.vlan_id,
    fastiron_vlan.trusted.vlan_id,
    fastiron_vlan.media.vlan_id,
  ]
}

# The uplink towards the DHCP server must be trusted.
resource "fastiron_interface" "uplink" {
  port                = "1/3/1"
  dhcp_snooping_trust = true
}
