# Changelog

## v0.1.0

The first release. It targets the ICX 7150 on FastIron 08.0.95; every
resource below was run against one (an ICX7150-C12-POE on 08.0.95rT211).
Other models and releases are untested.

### Provider

- Connects over SSH (`host`) or the serial console (`serial_device`,
  `serial_baud`), with `username` and `password`. Every setting can also
  come from a `FASTIRON_*` environment variable.
- `legacy_ssh` (default true) allows the SSH algorithms ICX firmware
  needs, such as ssh-rsa host keys. The host key must be in
  `~/.ssh/known_hosts` or the file named by `FASTIRON_KNOWN_HOSTS`.
- `enable_password` answers `enable` when the login lands in user exec;
  `previous_enable_password` is tried once when the switch refuses it,
  so `fastiron_enable_password` can change the password in one apply.
- `save_config` (default false) runs `write memory` once a batch of
  changes is done. Without it, changes are made to the running config
  only.
- `session_idle_timeout` keeps one session open between operations;
  the provider logs out when Terraform stops it.
- Every change is read back from the switch, and a change the switch
  did not make is an error. Lines the switch refuses (`Invalid input`,
  `Error -`, `ERROR:` and others) fail the apply.
- Debug logs (`TF_LOG_PROVIDER=DEBUG`) show the config sent, with
  passwords, hashes and SNMP communities redacted.

### Resources

- `fastiron_hostname`.
- `fastiron_vlan`: name, tagged and untagged ports and LAGs. A port
  moved between VLANs as untagged is first taken out of the old one.
- `fastiron_management_vlan`: which VLAN carries `management-vlan`.
- `fastiron_interface`: port name, enabled, forced speed, DHCP snooping
  trust, and spanning-tree root protect, BPDU guard and edge port.
- `fastiron_lag`: static and LACP link aggregation groups.
- `fastiron_spanning_tree`: per-VLAN spanning tree (on or off, 802.1D or
  802.1w, bridge and port priorities).
- `fastiron_igmp_snooping`: IGMP snooping per VLAN (passive or active,
  version).
- `fastiron_dhcp_snooping`: the VLANs with DHCP snooping on.
- `fastiron_ntp`: timezone, summer time and NTP servers.
- `fastiron_aaa`: login and web-server authentication lists, login
  privilege mode, `enable aaa console`.
- `fastiron_user`: local users, with an MD5-crypt password hash and a
  privilege level.
- `fastiron_enable_password`: the super-user enable password, as an
  MD5-crypt hash. It refuses a hash the provider's own `enable_password`
  does not match, so the provider cannot lock itself out.
- `fastiron_snmp_community`: SNMP v1/v2c communities.
- `fastiron_management_services`: the telnet server and HTTP/HTTPS web
  management.
- `fastiron_manager`: the SmartZone / cloud management agent.

### Data sources

- `fastiron_version`: software version and hardware identity.
- `fastiron_interfaces`: every data port (name, enabled, link, speed,
  duplex, STP state, PVID, MAC, LAG) and every LAG.

### Known limitations

- The switch masks the enable password and SNMP communities in its
  configuration, so the provider can tell that one is set but not
  which: a change made by hand is not noticed.
- Destroying `fastiron_lag` leaves its former ports disabled, as the
  switch does; enable them with `fastiron_interface`.
- Changing `fastiron_management_vlan`, `fastiron_spanning_tree` on the
  VLAN that carries the provider's session, or `fastiron_manager`'s
  port list can cut the session or take a minute; the docs of each say
  how to make the change safely.
