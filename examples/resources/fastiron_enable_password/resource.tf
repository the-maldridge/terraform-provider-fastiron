# The provider must know the new password before it is set:
#
#   provider "fastiron" {
#     enable_password = var.enable_password
#   }
#
# Make the hash with `openssl passwd -1`.
resource "fastiron_enable_password" "this" {
  password_hash = var.enable_password_hash
}
