variable "ops_password_hash" {
  description = "Made with: openssl passwd -1"
  type        = string
  sensitive   = true
}

# A read-only account for monitoring.
resource "fastiron_user" "ops" {
  name          = "ops"
  password_hash = var.ops_password_hash
  privilege     = 5
}
