package teamkeys

// This file is this repository's own; the rest of the package is the server's (docs/PROTOCOL.md),
// so what a caller of these functions owes is written here and not beside them.
//
// OpenEnvelope and OpenIdentityEnvelope prove one thing: whoever holds the private half of the
// sender key they were GIVEN sealed this content key, for this recipient, notebook and generation.
// They do not know whose key that is or what its owner may do, and the server chooses which
// envelopes, members, roles and identity keys a device sees. EnvelopeSender proves nothing at all.
//
// So before a key is used, or anything is stored or shown as verified because an envelope opened,
// the caller must check that
//
//  1. the server does not report an older generation of the notebook than this device has seen;
//  2. the algorithm is not weaker than this identity must accept for that generation;
//  3. the sender is this identity itself or a member who is an owner or admin now;
//  4. the sender's key is the one pinned for that person; on first contact it is pinned together
//     with the key it brought, which is trust on first use and not verification;
//  5. the key is the same one that was accepted for that generation before, if any was.
//
// One exception: a key for a generation below the highest one accepted by these rules may come
// from anybody pinned before, because its sender may have left. Rule 5 still holds for it.
//
// In this app the only caller is openKeyring in internal/engine/trust.go, for openBook in sync.go.
