data "fastiron_interfaces" "all" {}

# BPDU guard on every copper port of unit 1, module 1 that is not in a LAG.
resource "fastiron_interface" "edge" {
  for_each = {
    for p in data.fastiron_interfaces.all.ports : p.port => p
    if startswith(p.port, "1/1/") && p.lag_id == null
  }
  port           = each.key
  stp_bpdu_guard = true
}

output "ports_up" {
  value = [for p in data.fastiron_interfaces.all.ports : p.port if p.up]
}
