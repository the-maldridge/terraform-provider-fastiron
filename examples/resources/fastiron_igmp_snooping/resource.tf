# Snoop IGMP in the media VLAN; the router there is the querier.
resource "fastiron_igmp_snooping" "media" {
  vlan_id = fastiron_vlan.media.vlan_id
  mode    = "passive"
}
