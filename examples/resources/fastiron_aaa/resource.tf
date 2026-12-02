# Local users for SSH, the web UI and the console.
resource "fastiron_aaa" "this" {
  login          = ["local"]
  web_server     = ["local"]
  enable_console = true
}
