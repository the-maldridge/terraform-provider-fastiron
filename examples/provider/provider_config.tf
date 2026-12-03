provider "fastiron" {
  host     = var.switch_host
  username = var.switch_user
  password = var.switch_pass

  # Needed only when the switch has an enable password.
  enable_password = var.switch_enable_pass

  # Write the running config to flash once changes are done.
  save_config = true
}
