# SSH only: telnet and the web interface off.
resource "fastiron_management_services" "this" {
  telnet = false
  http   = false
  https  = false
}
