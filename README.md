# go-fragglerock

Clients for the vendors Farcloser's infrastructure talks to, one package per vendor:

| Package | Vendor | What it covers |
| --- | --- | --- |
| [`desec`](./desec) | [deSEC](https://desec.io) | a domain and its DNSSEC keys, a zone's record sets, the account's tokens and their policies |
| [`gandi`](./gandi) | [Gandi](https://www.gandi.net) | a registration, its nameservers and its DNSSEC keys |

```go
import "go.farcloser.world/fragglerock/desec"
```

Each package is a typed client for the part of one vendor's API that is used here, and
nothing else. The caller supplies the token and the `*http.Client`, which carries the
retries and the rate limiting; a package reads no environment, file or keychain. None
holds a desired state, a diff or a plan: what to make of the vendor's answers is the
consumer's.

The two packages come from [dnsctl](https://github.com/farcloser/dnsctl), which
reconciles a zones file against both services.
