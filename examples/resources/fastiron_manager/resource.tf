# Not managed by SmartZone or RUCKUS One: stop the agent and its
# registrar lookups.
resource "fastiron_manager" "this" {
  enabled   = false
  registrar = false
}
