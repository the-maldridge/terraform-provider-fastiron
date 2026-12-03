resource "fastiron_ntp" "this" {
  timezone    = "us pacific"
  summer_time = true
  servers     = ["172.16.34.1", "pool.ntp.org"]
}
