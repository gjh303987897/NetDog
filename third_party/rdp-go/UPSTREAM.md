# rdp-go

This directory contains the Go library packages NetDog uses from
[`github.com/hq0101/rdp-go` v0.3.0](https://github.com/hq0101/rdp-go/tree/v0.3.0),
commit `5d938cf88e5f4f4129164d15fbd50cfa76686e9d`, under the included Apache
2.0 license. NetDog builds this copy through the replacement in its root
`go.mod`.

The changes are in `mcs/data.go`, `session.go` and `pdu/codecs.go`. They allow
FreeRDP Shadow to send a short MCS payload with a two-byte length field, use
the assigned user ID as a sender on the desktop I/O channel and advertise
NSCodec with a reserved server capability. `ErrActivation` lets NetDog report
a desktop setup error separately from a login error.

When updating the upstream version, review those compatibility changes and
run NetDog's `TestRDPLive` against a FreeRDP Shadow server using NLA and a
trusted certificate or a verified certificate fingerprint.
