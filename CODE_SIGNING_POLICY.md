# NetDog Code Signing Policy

NetDog builds its desktop packages locally from the source revisions in the
NetDog repository. Portable packages made by `netdog-build` are unsigned.
Platform signing uses credentials controlled by the NetDog release maintainer.
[Source repository](https://github.com/gjh303987897/NetDog) ·
[Releases](https://github.com/gjh303987897/NetDog/releases) ·
[Release guide](docs/features/release-signing.md)

The release maintainer reviews the source revision and artifact scope before
signing. Bundled third-party binaries retain their upstream signatures where
applicable. Changes to release configuration and signing permissions require
maintainer review.

Signing keys stay outside the repository. If a signing credential or signed
artifact may be compromised, the maintainer stops signing and publishing,
investigates the incident, and requests revocation when appropriate.
