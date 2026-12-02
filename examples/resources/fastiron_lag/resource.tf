# An LACP uplink on two SFP+ ports.
resource "fastiron_lag" "uplink" {
  name   = "uplink"
  type   = "dynamic"
  lag_id = 1
  ports  = ["1/3/1", "1/3/2"]
}

# The switch moves the ports' VLAN membership to the LAG; refer to the
# LAG so it exists first.
resource "fastiron_vlan" "lan" {
  vlan_id     = 10
  name        = "LAN"
  tagged_lags = [fastiron_lag.uplink.lag_id]
}
