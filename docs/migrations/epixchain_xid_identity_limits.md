# EpixChain: xID linked identity limits and removal

A name could link any number of identities, and a revoked identity stayed in
the name's record forever. Every link, unlink and proof reads all of a name's
identity records, so a name that rotates keys often would keep getting more
expensive to use. This change caps the records per name and lets the owner
remove revoked ones.

## What changes

### Limits

- A name holds at most 32 linked identity records, active and revoked together
  (`types.MaxLinkedIdentitiesPerName`).
- Linking a new address to a name that already has 32 records fails with
  `ErrTooManyLinkedIdentities` (code 28). The message contains "too many
  linked identities", says the maximum is 32, and says to remove a revoked
  identity first.
- Linking an address the name already has a record for (a label update, or
  re-activating a revoked identity) replaces that record, so it works at the
  cap.
- A name that already has more than 32 records keeps them, but cannot add new
  ones until it is under the cap. No such name exists on mainnet.
- `MsgLinkIdentity` and the precompile's `linkIdentity` reject a label longer
  than 64 bytes ("identity label is too long") or an address longer than 128
  bytes ("identity address is too long"), both `ErrInvalidIdentity`.

### Removing a revoked identity

- New `MsgRemoveIdentity{owner, name, tld, address}`, CLI
  `epixd tx xid remove-identity [name] [tld] [address]`, and precompile method
  `removeIdentity(string name, string tld, string identityAddress) returns (bool)`
  with event `IdentityRemoved(string name, string tld, string identityAddress)`.
  Only the name's owner may send it.
- It only removes revoked records. An active one fails with
  `ErrIdentityNotRevoked` (code 29, "identity is not revoked"): unlink it
  first. A missing one fails with `ErrIdentityNotFound`.
- The record is deleted, which frees its slot, and the name's leaf is updated,
  so `ResolveWithProof` and the attested digest no longer contain it. The
  content root is built from active identities only, so it does not change.
  The Cosmos event is `xid_identity_removed` with `name` and `address`. It
  is emitted for the message and for the precompile call.
- The address stays bound to the name (the reverse index entry is kept). It
  can never be linked to another name. The same name can link it again later,
  and it then starts as a new identity: active, with no revocation.
- `ReverseResolveByIdentity` (gRPC and precompile) no longer returns the name
  for a removed identity. A revoked identity that was not removed resolves as
  before.
- Content signed by a removed key before it was revoked can no longer be
  matched to the name through the chain, since the record with its revocation
  height is gone.

### Transfers

- Transferring a name revokes its active linked identities. They are keys of
  the previous owner, and an active identity may sign content as the name and
  holds a place in the RLN roster.
- Each one is revoked as an unlink does it: the record stays, marked revoked
  at the transfer height, so content signed before the transfer still
  verifies, and its RLN commitment is released. The content root is stored
  again (it is empty when no active identity is left).
- The transfer emits `xid_identity_unlinked` for each revoked identity and
  `xid_content_root_updated`. The precompile's `transferName` logs
  `IdentityUnlinked` for each one and `ContentRootUpdated`, after
  `NameTransferred`.
- For each revoked identity that held an RLN commitment the transfer also
  emits `xid_rln_commitment_set` with an empty `commitment` and the released
  one in `previous_commitment`.
- A primary name that changes with the transfer is reported as well. See
  [input rules, events, genesis fields and CLI](epixchain_xid_input_rules_events_genesis.md).
- The addresses stay bound to the transferred name. The previous owner cannot
  link them to another name. The new owner can link one again or remove the
  revoked records.
- The profile and DNS records are not changed. They travel with the name.
- A transfer of a name with 32 active identities reads and writes all 32
  records. Through the precompile that is about 320,000 gas of store work
  with ordinary addresses and labels (about 490,000 with every address and
  label at its maximum length), against about 50,000 for a name without
  identities.

## Upgrade

- Consensus-breaking: a new message type, a new precompile method, and new
  reject rules on `MsgLinkIdentity` and `linkIdentity`. Ship it in a
  coordinated upgrade at an agreed height.
- No store migration. Existing records are unchanged and no name is above the
  cap.
- The new reject rules are not gated by height. A node that replays blocks
  from before the upgrade with this binary would reach a different app hash
  if an earlier `MsgLinkIdentity` had a label over 64 bytes, an address over
  128 bytes, or was a 33rd record on a name. Before picking the height, check
  mainnet state for long labels and addresses, not only the record count.
- Genesis import (`InitGenesis`) now writes identity records as exported: a
  revoked identity stays revoked with its revocation height and time, and
  `added_at` is kept. Before this change every imported identity came back
  active with `added_at` set to the import height. An entry with no `active`
  field and no revocation height still imports as active, so hand-written
  genesis files behave as before. Import does not check the cap, so a name
  above it starts with all its records and cannot add more.
- Genesis export carries the addresses of removed identities in a new
  `removed_identities` field, so a removed address is still bound to its name
  after an export and import. The entry of an identity removed by this
  release names its address. A genesis file without the field imports as
  before.
- Identity addresses are stored as given, not in a canonical form, so the
  "never linked to another name" rule only holds for the exact string. After
  `epix1abc` is removed from one name, `EPIX1ABC` can be linked to another.
  This was already true for revoked addresses. EpixNet compares the lowercase
  address recovered from a signature, so the other spelling never matches
  signed content.

## Clients

- The xID xite shows "N of 32 identity records", lists revoked identities with
  a Remove button, and stops the link flow at the cap before asking the wallet
  to sign.
