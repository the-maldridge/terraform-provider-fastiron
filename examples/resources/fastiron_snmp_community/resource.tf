variable "snmp_community" {
  type      = string
  sensitive = true
}

# Read-only SNMP for the monitoring server.
resource "fastiron_snmp_community" "monitoring" {
  community = var.snmp_community
  access    = "ro"
}
