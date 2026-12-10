# EpixChain: xID registration commitments, identity link proofs and new precompile methods in v0.7.6

From the v0.7.6 upgrade height, two xID writes take an extra input and the old
forms stop working:

- **Registering a name takes two transactions.** A commitment first, then the
  registration in a later block that reveals it.
- **Linking an identity needs the identity's signature.** The identity key
  signs a statement that names the chain, the name, the owner and the
  identity, and the link carries that signature. Re-linking an identity that
  is already active on the name (to change its label or RLN commitment) is
  the one exception.

The precompile also gains read methods and a `setRlnCommitment` write.

Names, profiles, DNS records and identities that exist at the upgrade are not
changed. Nobody has to register or link again. Only new registrations and new
links (including re-linking a revoked identity and re-linking after a transfer,
which revokes every identity of the name) need the new inputs.

Clients that register names or link identities (the xID xite and the EpixNet
node) must ship their update before the upgrade height. Until they do,
registering and linking fail on the upgraded chain.

## Registering a name

### Why

A registration used to be one transaction that named the name. Anyone who saw
it pending (a validator, or anyone watching the mempool) could send their own
registration of the same name first. Now the first transaction only carries a
hash, so the name is not visible until the registration that reveals it, and
by then only the account that committed can use the commitment.

### Steps

1. Pick 32 random bytes, the secret. Keep them until step 3.
2. Send the commitment:

   ```
   commitment = sha256(name || 0x00 || tld || 0x00 || owner || secret)
   ```

   `name` and `tld` are the lowercase forms the chain stores (the chain
   lowercases what it is given, so hash the lowercase form). `owner` is the
   20-byte account address that will register, and `secret` the 32 bytes. In
   Solidity: `sha256(abi.encodePacked(name, bytes1(0), tld, bytes1(0), owner, secret))`.

   Because the owner is in the hash, a commitment copied by another account
   is of no use to it.

3. From the next block on, and for 14,400 blocks after the commitment (about
   a day at 6 second blocks), register the name with the secret, from the
   same account. The registration uses the commitment up.

The fee is charged at registration, as before. A commitment costs only gas.

### Precompile

| Method | Change |
| --- | --- |
| `commitName(bytes32 commitment)` | New. Emits `NameCommitted(address indexed owner, bytes32 commitment)`. |
| `register(string name, string tld, bytes32 secret)` | Was `register(string,string)`. The old selector no longer exists, so a call to it reverts. |
| `getNameCommit(address owner, bytes32 commitment) view returns (uint64 committedAt, uint64 registerFrom, uint64 expiresAt)` | New. All zero when there is no such commitment, or it was used or pruned. |

### Cosmos messages and CLI

- New `MsgCommitName { owner, commitment (32 bytes) }`.
- `MsgRegisterName` gains `secret` (32 bytes, field 4). A message without it
  fails `ValidateBasic`.
- `epixd tx xid commit-name [name] [tld] [secret]` computes the commitment
  for the `--from` account and sends it. `[secret]` is 64 hex characters, for
  example from `openssl rand -hex 32`.
- `epixd tx xid register [name] [tld] [secret]` takes the same secret.

### Errors

| Error | When |
| --- | --- |
| `ErrInvalidNameCommit` (30) | A commitment or secret that is not 32 bytes. |
| `ErrNameCommitNotFound` (31) | No commitment from this account for this name, TLD and secret. |
| `ErrNameCommitTooNew` (32) | Registered in the same block as the commitment. |
| `ErrNameCommitExpired` (33) | More than 14,400 blocks after the commitment. Commit again. |
| `ErrNameCommitExists` (34) | The same commitment again while the first is still usable. |

### Storage and events

- Commitments are stored under two new key prefixes (by owner, and by height
  for pruning). At the start of every block up to 1,000 expired commitments
  are deleted.
- Every commitment emits the Cosmos event `xid_name_committed` with `owner`
  and `commitment` (hex).
- Commitments are not part of genesis export. A chain restarted from an
  export starts at a new height, so an old commitment would have the wrong
  age anyway. Pending registrations commit again.

## Linking an identity

### Why

A name owner could link any identity address to their name, including one
they do not control. Because an identity address can only ever be linked to
one name, this let an owner claim someone else's identity address for their
name, and the real holder could then never link it to their own. Now the
identity has to agree.

### The statement

The identity key signs this text (five lines, `\n` between them, no newline at
the end):

```
EpixChain xID identity link
chain: <chain ID, for example epix_1916-1>
name: <name>.<tld>
owner: <owner account address, bech32>
identity: <identity address>
```

`name` and `tld` are lowercase. `owner` is the bech32 account address that
sends the link: for a precompile call, the caller's address in bech32 form.

The signature uses EpixNet's signed message format (`epix_crypt::sign`): the
Bitcoin signed message digest,
`sha256(sha256("\x18Bitcoin Signed Message:\n" || varint(len) || statement))`,
signed with secp256k1. It is 65 bytes: a header of 27 to 30 (27 + recovery
id), then r and s, with s in the lower half of the curve order. EpixNet
returns it base64 encoded. The identity address is
`bech32("epix", last 20 bytes of keccak256(X || Y))` of the signing key, which
is how EpixNet derives identity addresses.

The statement names the owner, so after a transfer the new owner cannot reuse
the proof the identity gave the previous owner. It names the chain, so a
proof for another chain does not work here.

### Re-linking an active identity

The signature may be left empty when the identity is already linked to this
name and active, for example to change its label from a computer that does
not hold the identity key. The identity agreed to this name when it was
linked, and a re-link cannot move it anywhere else. A signature that is given
is always checked, even when none is needed. A revoked identity, including
every identity of a transferred name, needs a new signature.

### Precompile

| Method | Change |
| --- | --- |
| `linkIdentity(string name, string tld, string identityAddress, string label, string rlnCommitment, bytes identitySignature)` | Was the same without `identitySignature`. The old selector no longer exists. Pass empty bytes to re-link an active identity. |

### Cosmos messages and CLI

- `MsgLinkIdentity` gains `identity_signature` (field 5): 65 bytes, or empty
  for the re-link of an active identity. Any other length fails
  `ValidateBasic`.
- `epixd tx xid link-identity` takes `--identity-signature <base64>`,
  required unless the identity is active on the name.

### Errors and gas

- `ErrInvalidIdentityProof` (35): the signature is missing (and the identity
  is not active on the name), malformed, or signed by another key or over
  another statement. The message names the
  address that did sign, which helps spot a wrong owner or chain ID.
- Checking the signature costs 3,000 gas, the price of the EVM `ecrecover`.
  A re-link without a signature does not pay it.
- A malformed identity address is still refused with `ErrInvalidIdentity`,
  before the signature is checked.

`unlinkIdentity`, `removeIdentity` and `setRlnCommitment` do not need a
signature: they only take something away from a name the sender owns, or
change a commitment of an identity that already agreed to the link.

## New precompile methods

| Method | Returns |
| --- | --- |
| `setRlnCommitment(string name, string tld, string identityAddress, string rlnCommitment)` | Write, owner only. Sets or (with `""`) clears an active identity's RLN commitment, like `MsgSetRlnCommitment`. Emits `RlnCommitmentSet(string name, string tld, string identityAddress, string rlnCommitment)`. |
| `getNamesByOwner(address owner, uint64 offset, uint64 limit)` | `(string[] names, string[] tlds)`: up to `limit` names (at most 100; 0 means 100), skipping the first `offset`. Fewer than `limit` means the end. |
| `getTLD(string tld)` | `(bool exists, bool enabled, uint32[] maxLengths, uint256[] prices)`: a name of up to `maxLengths[i]` characters costs `prices[i]` of the fee denom. |
| `getParams()` | `(string feeDenom, uint32 minNameLength, uint32 maxNameLength)`. |
| `getDNSRecords(string name, string tld)` | `(uint16[] recordTypes, string[] values, uint32[] ttls)`: every record of the name, in record type order. |
| `getNameCommit(address owner, bytes32 commitment)` | See above. |

## Upgrade

Nothing is migrated. The new key prefixes start empty, and the new rules apply
to transactions from the upgrade height on, which the v0.7.6 handler
(`UpgradeName_v0_7_6`) already marks.
