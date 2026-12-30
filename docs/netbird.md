# NetBird

Settings > Remote Network > NetBird installs the NetBird client and registers
the device with NetBird Cloud or with a self-hosted management server.

The API is under `/api/extensions/netbird`:

| Endpoint | Method | Purpose |
| --- | --- | --- |
| `/status` | GET | State, addresses and access URLs |
| `/install`, `/uninstall` | POST | Add or remove the client |
| `/start`, `/stop`, `/restart` | POST | Control the service |
| `/login`, `/login/cancel` | POST | Register the device, or abort the SSO login |
| `/logout` | POST | Deregister the device |

All routes require authentication. Every POST accepts the sensitive-action
`challenge`.

## Login

`POST /login` takes:

| Field | Meaning |
| --- | --- |
| `managementUrl` | `https://host[:port]` of the management server, an IPv6 address in brackets. Empty keeps the server the daemon already has, which is NetBird Cloud on a new device. |
| `setupKey` | Optional, at most 128 letters, digits and `-`. With it the device registers without a browser login. It is passed to the daemon and not stored by NanoKVM. |

Without a setup key the status changes to `authorizing` and carries `authUrl`
and `userCode` of that server's SSO login.

Errors: `invalidRequest`, `invalidServer`, `invalidSetupKey`, `startRequired`,
`keyLoginFailed` (login with a setup key failed) and `loginFailed`.

The management server is kept in the daemon's configuration only. Start,
restart and enable do not change it.

## Status

| Field | Set | Meaning |
| --- | --- | --- |
| `state` | always | `notInstalled`, `installing`, `stopped`, `notLogin`, `authorizing`, `connecting`, `connected`, `offline` or `error` |
| `busy`, `enabled`, `running`, `version` | | Service state and client version |
| `error` | on a failure | Error code |
| `authUrl`, `userCode` | `authorizing` | SSO login to complete in a browser |
| `name` | when the daemon knows it | FQDN of the peer |
| `ip` | connected, if the peer has one | NetBird IPv4 address |
| `ipv6` | connected, if the peer has one | NetBird IPv6 address |
| `nameUrl` | connected and enabled | Access URL by FQDN, only if the FQDN is a plain host name |
| `ipv6Url` | connected and enabled | Access URL by IPv6 address |
| `accessUrl` | connected and enabled | Access URL by IPv4 address |
| `managementUrl` | `notLogin` | Server a login would register with |

The device counts as connected when the management connection is up and the
peer has an IPv4 or an IPv6 address. The page offers the access URLs in this
order: `nameUrl`, `ipv6Url`, `accessUrl`.
