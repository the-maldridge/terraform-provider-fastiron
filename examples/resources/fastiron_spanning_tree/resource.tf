# Rapid spanning tree on the LAN VLAN, with this switch preferred as root.
resource "fastiron_spanning_tree" "lan" {
  vlan_id  = fastiron_vlan.lan.vlan_id
  protocol = "802-1w"
  priority = 4096
}

# A host port: forward at once, and shut it if a switch appears.
resource "fastiron_interface" "desk" {
  port                = "1/1/4"
  stp_admin_edge_port = true
  stp_bpdu_guard      = true
}
