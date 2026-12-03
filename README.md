# terraform-provider-fastiron

A Terraform provider for Ruckus FastIron (ICX) switches. It drives the
switch's CLI over SSH or the serial console with
[bowden](https://github.com/the-maldridge/bowden), reads every change
back from the running config, and fails when the switch did not make it.

It targets the ICX 7150 on FastIron 08.0.95, and every resource has been
run against one. Other models and releases are untested.

## Using it

```terraform
terraform {
  required_providers {
    fastiron = {
      source  = "the-maldridge/fastiron"
      version = "~> 0.1"
    }
  }
}

provider "fastiron" {
  host     = "192.0.2.10"
  username = "super"
  password = var.switch_password

  # Write the running config to flash once changes are done.
  save_config = true
}

resource "fastiron_vlan" "lan" {
  vlan_id        = 10
  name           = "LAN"
  tagged_ports   = ["1/3/1"]
  untagged_ports = ["1/1/1", "1/1/2", "1/1/3"]
}
```

The switch's SSH host key must be trusted first:
`ssh-keyscan -t rsa <host> >> ~/.ssh/known_hosts`.

The [documentation](docs/index.md) covers the provider settings and
every resource and data source, with examples in [examples](examples).

| Resources | |
|---|---|
| `fastiron_hostname` | the hostname |
| `fastiron_vlan` | VLANs with tagged and untagged ports and LAGs |
| `fastiron_management_vlan` | the VLAN that carries `management-vlan` |
| `fastiron_interface` | port name, enabled, speed, DHCP trust, STP protections |
| `fastiron_lag` | static and LACP link aggregation |
| `fastiron_spanning_tree` | per-VLAN 802.1D / 802.1w and priorities |
| `fastiron_igmp_snooping` | IGMP snooping per VLAN |
| `fastiron_dhcp_snooping` | the VLANs with DHCP snooping |
| `fastiron_ntp` | timezone, summer time, NTP servers |
| `fastiron_aaa` | login authentication lists |
| `fastiron_user` | local users (MD5-crypt hashes) |
| `fastiron_enable_password` | the super-user enable password |
| `fastiron_snmp_community` | SNMP v1/v2c communities |
| `fastiron_management_services` | telnet and HTTP/HTTPS management |
| `fastiron_manager` | the SmartZone / cloud agent |

Data sources: `fastiron_version` and `fastiron_interfaces`.

## Things to know

- Changes go to the running config. Set `save_config` to write them to
  flash, or they are lost when the switch reboots.
- Settings a resource leaves out are held at the firmware default, and
  destroying a resource puts the default back.
- A change that could cut the provider off its own session (the
  management VLAN, spanning tree on that VLAN, AAA) is best made over
  the serial console: set `serial_device` instead of `host`.
- Without an enable password (`fastiron_enable_password`), any user
  reaches privileged exec with `enable`, whatever its privilege level.

## Developing

```sh
make test   # unit tests; no switch needed
make docs   # regenerate docs/ with tfplugindocs
```

Tests run against recorded sessions and an emulator of the switch's
config, so they need no hardware. `AGENTS.md` has the contributor rules,
`PLAN.md` the scope and `HANDOFF.md` what was learned on hardware.

To try a local build, point Terraform at it with a `dev_overrides`
block in a CLI configuration file:

```hcl
provider_installation {
  dev_overrides {
    "the-maldridge/fastiron" = "/path/to/directory/with/the/binary"
  }
  direct {}
}
```

Releases are built by GoReleaser from a `v*` tag; the release notes are
that version's section of `CHANGELOG.md`.
