# go-fragglerock

Clients for the vendors Farcloser's infrastructure talks to, one package per vendor:

| Package | Vendor | What it covers |
| --- | --- | --- |
| [`desec`](./desec) | [deSEC](https://desec.io) | a domain and its DNSSEC keys, a zone's record sets, the account's tokens and their policies |
| [`gandi`](./gandi) | [Gandi](https://www.gandi.net) | a registration, its nameservers and its DNSSEC keys |
| [`github`](./github) | [GitHub](https://github.com) | a repository's settings and what guards it: its security features, what GitHub Actions may, its rulesets, environments and secrets' names, who has access, its webhooks and deploy keys, and its files; an organization's settings, owners, repositories, teams, apps, tokens and security configurations; an account. Its `Writer` changes a repository's settings, security features, topics, rulesets and environments, what GitHub Actions may, a team's permission on a repository, and an organization's settings, what GitHub Actions may in it, and its security configurations. It reads a repository's open pull requests, a reference and how two commits compare, opens a pull request and labels it, and reads and sets the account's subscription |

```go
import "go.farcloser.world/fragglerock/desec"
```

Each package is a typed client for the part of one vendor's API that is used here, and
nothing else. The caller supplies the token and the `*http.Client`, which carries the
retries and the rate limiting; a package reads no environment, file or keychain. None
holds a desired state, a diff or a plan: what to make of the vendor's answers is the
caller's.

What reads and what writes are apart in each package, each made with a token of its
own: a `Reader` has no method that changes anything at the vendor, so that what only
looks is given a token that can only look.

```go
reader, err := desec.NewReader(httpClient, desec.DefaultBaseURL, readToken)
writer, err := desec.NewWriter(httpClient, desec.DefaultBaseURL, writeToken)
```

A vendor's refusal is a `*fragglerock.Error`, with the status and what the vendor said;
`errors.Is` tells one that is `fragglerock.ErrNotFound`, `fragglerock.ErrUnauthorized` or
`fragglerock.ErrRateLimited`, and a refusal carries the wait the vendor asks for. Nothing
here waits or asks again: that is the caller's, or its `*http.Client`'s. GitHub refuses
for the rate of the requests with more than one status, and `github.Limited` tells such
an answer, and its wait, for a client that does wait.

A write that a vendor answers with a 301, a 302 or a 303 is refused, with that status:
`net/http` would follow it with a GET, and report the read's success as the write's.
