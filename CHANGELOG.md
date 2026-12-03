# Changelog

## Unreleased

- Provider scaffold: connection, session handling and the FastIron platform (unverified against hardware).
- `fastiron_version` data source.
- `fastiron_hostname` resource. Destroying it runs `no hostname`, which reverts to the firmware default.
- `fastiron_vlan` resource. A port that moves between VLANs as untagged is first removed from the VLAN it leaves, because FastIron refuses a port untagged in two VLANs.
- `fastiron_management_vlan` resource: which VLAN carries `management-vlan`. The VLAN must exist. FastIron refuses a second management VLAN, so a change unmarks the old VLAN first; the switch's address moves with it, so change it over the console.
- `fastiron_interface` resource: port name, enabled, forced speed (`speed`, such as `1000-full` for an SFP+ port at 1G) and DHCP snooping trust of one Ethernet port. Destroying it resets the port to its defaults.
- `fastiron_dhcp_snooping` resource: the set of VLANs with DHCP snooping on.
- `fastiron_aaa` resource: the login and web-server authentication method lists, login privilege mode, and `enable aaa console`.
- `fastiron_management_services` resource: switches the telnet server and HTTP/HTTPS web management on and off.
- `fastiron_user` resource: local users, with the password given as an MD5-crypt hash and read back from `show users`, and the privilege level.
- `fastiron_manager` resource: the SmartZone / cloud management agent (`manager disable`, `manager registrar`, `manager port-list`).
- `fastiron_lag` resource: link aggregation groups (static or LACP), and `tagged_lags`/`untagged_lags` on `fastiron_vlan`. A running config with LAG members in a VLAN no longer fails to parse.
- `fastiron_spanning_tree` resource: per-VLAN spanning tree (on/off, 802.1D or 802.1w, bridge and port priorities); `stp_root_protect`, `stp_bpdu_guard` and `stp_admin_edge_port` on `fastiron_interface`.
- `fastiron_interfaces` data source: every data port (name, enabled, link, speed, duplex, STP state, PVID, MAC, LAG) and every LAG.
- `fastiron_ntp` resource: timezone (`clock timezone`), `clock summer-time` and the servers of the `ntp` block.
- `fastiron_snmp_community` resource: an SNMP community (`ro` or `rw`). The switch masks communities, so only the presence of one with the access is read; the string is redacted from logs and errors.
- `fastiron_igmp_snooping` resource: IGMP snooping per VLAN (`multicast passive|active`, `multicast version`).
- `fastiron_enable_password` resource: the super-user enable password, as an MD5-crypt hash; refuses a hash the provider's own `enable_password` does not match. The `enable_password` login path is now verified on hardware.
- Provider setting `previous_enable_password` (`FASTIRON_PREVIOUS_ENABLE_PASSWORD`): tried once when `enable` refuses `enable_password`, so the enable password can be changed in one apply.
- `ERROR:` (as in `ERROR: MANAGEMENT VLAN has been configured as 10`) counts as a refused command.
- Fix: changing `fastiron_hostname`'s `hostname` failed with "Provider produced inconsistent result after apply" (the id kept its old value in the plan).
- Fix: a session kept open for reuse was abandoned when Terraform stopped the provider; on the serial console that left the console logged in. The provider now logs out on exit.
- `legacy_ssh` provider option (default true) enables the SSH algorithms ICX firmware needs, such as ssh-rsa.
- `serial_device` and `serial_baud` provider options: manage the switch over its serial console (login at the console prompt), for changes that may cut off the network path. The collector takes `FASTIRON_SERIAL_DEVICE` too.
- Fix: the user exec prompt pattern matched the first piece of `Invalid input ->`, which a slow line (the console) delivers on its own.
- Debug logs (`TF_LOG_PROVIDER=DEBUG`) show the config sent to the switch, with password arguments redacted.
