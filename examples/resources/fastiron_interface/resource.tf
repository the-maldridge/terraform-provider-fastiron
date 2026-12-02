# The uplink towards the DHCP server.
resource "fastiron_interface" "uplink" {
  port                = "1/3/1"
  name                = "edge0 sfp-sfpplus4"
  dhcp_snooping_trust = true
}

# An unused port, shut.
resource "fastiron_interface" "spare" {
  port    = "1/1/11"
  enabled = false
}

# An SFP+ port with a 1G optic.
resource "fastiron_interface" "sfp_1g" {
  port  = "1/3/2"
  speed = "1000-full"
}
