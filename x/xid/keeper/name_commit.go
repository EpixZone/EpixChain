package keeper

import (
	"encoding/binary"
	"encoding/hex"

	"github.com/cosmos/evm/x/xid/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// GetNameCommit returns the height at which owner stored commitment.
func (k Keeper) GetNameCommit(ctx sdk.Context, owner sdk.AccAddress, commitment []byte) (uint64, bool) {
	bz := ctx.KVStore(k.storeKey).Get(types.NameCommitKey(owner.Bytes(), commitment))
	if len(bz) != 8 {
		return 0, false
	}
	return binary.BigEndian.Uint64(bz), true
}

func (k Keeper) deleteNameCommit(ctx sdk.Context, owner sdk.AccAddress, commitment []byte, height uint64) {
	store := ctx.KVStore(k.storeKey)
	store.Delete(types.NameCommitKey(owner.Bytes(), commitment))
	store.Delete(types.NameCommitByHeightKey(height, owner.Bytes(), commitment))
}

// StoreNameCommit stores owner's commitment to a name registration at the current
// height. A commitment that is still usable cannot be stored again (that
// would restart its age); an expired one that is not pruned yet is replaced.
func (k Keeper) StoreNameCommit(ctx sdk.Context, owner sdk.AccAddress, commitment []byte) error {
	if err := types.ValidateOwnerAddress(owner); err != nil {
		return err
	}
	if err := types.ValidateNameCommitBytes("commitment", commitment); err != nil {
		return err
	}

	height := uint64(ctx.BlockHeight()) //nolint:gosec // G115
	if existing, found := k.GetNameCommit(ctx, owner, commitment); found {
		if height-existing <= types.NameCommitMaxAgeBlocks {
			return types.ErrNameCommitExists.Wrapf("committed at height %d", existing)
		}
		k.deleteNameCommit(ctx, owner, commitment, existing)
	}

	store := ctx.KVStore(k.storeKey)
	store.Set(types.NameCommitKey(owner.Bytes(), commitment), binary.BigEndian.AppendUint64(nil, height))
	store.Set(types.NameCommitByHeightKey(height, owner.Bytes(), commitment), []byte{})

	ctx.EventManager().EmitEvent(sdk.NewEvent(
		"xid_name_committed",
		sdk.NewAttribute("owner", owner.String()),
		sdk.NewAttribute("commitment", hex.EncodeToString(commitment)),
	))
	return nil
}

// ConsumeNameCommit checks that owner committed to registering name.tld with
// secret between NameCommitMinAgeBlocks and NameCommitMaxAgeBlocks ago, and
// deletes the commitment. name and tld must be in their stored form.
func (k Keeper) ConsumeNameCommit(ctx sdk.Context, owner sdk.AccAddress, tld, name string, secret []byte) error {
	if err := types.ValidateNameCommitBytes("secret", secret); err != nil {
		return err
	}
	commitment := types.ComputeNameCommitment(name, tld, owner.Bytes(), secret)
	committedAt, found := k.GetNameCommit(ctx, owner, commitment)
	if !found {
		return types.ErrNameCommitNotFound.Wrapf(
			"no commitment %s from %s for %s.%s; send a name commitment first",
			hex.EncodeToString(commitment), owner, name, tld,
		)
	}

	height := uint64(ctx.BlockHeight()) //nolint:gosec // G115
	age := height - committedAt
	if age < types.NameCommitMinAgeBlocks {
		return types.ErrNameCommitTooNew.Wrapf(
			"committed at height %d, register from height %d", committedAt, committedAt+types.NameCommitMinAgeBlocks,
		)
	}
	if age > types.NameCommitMaxAgeBlocks {
		return types.ErrNameCommitExpired.Wrapf(
			"committed at height %d, it could be used until height %d", committedAt, committedAt+types.NameCommitMaxAgeBlocks,
		)
	}

	k.deleteNameCommit(ctx, owner, commitment, committedAt)
	return nil
}

// RegisterNameWithCommit consumes the owner's commitment for name.tld and
// registers the name. Both the Msg server and the precompile register
// through it.
func (k Keeper) RegisterNameWithCommit(ctx sdk.Context, owner sdk.AccAddress, tld, name string, secret []byte) (primarySet bool, err error) {
	// An owner that cannot hold a name is refused as such, not as a missing
	// commitment (it could not have stored one).
	if err := types.ValidateOwnerAddress(owner); err != nil {
		return false, err
	}
	if err := k.ConsumeNameCommit(ctx, owner, tld, name, secret); err != nil {
		return false, err
	}
	return k.RegisterNameRecord(ctx, owner, tld, name)
}

// PruneExpiredNameCommits deletes up to NameCommitPruneLimit commitments that
// are older than NameCommitMaxAgeBlocks. It runs every block, outside the
// transactions' gas.
func (k Keeper) PruneExpiredNameCommits(ctx sdk.Context) {
	height := uint64(ctx.BlockHeight()) //nolint:gosec // G115
	if height <= types.NameCommitMaxAgeBlocks {
		return
	}
	// Commitments at heights below this one are expired.
	cutoff := height - types.NameCommitMaxAgeBlocks

	store := ctx.KVStore(k.storeKey)
	start := types.NameCommitByHeightPrefix()
	end := types.NameCommitByHeightKey(cutoff, nil, nil)
	iterator := store.Iterator(start, end)
	var keys [][]byte
	for ; iterator.Valid() && len(keys) < types.NameCommitPruneLimit; iterator.Next() {
		keys = append(keys, iterator.Key())
	}
	iterator.Close()

	ownerLen := types.OwnerAddressLength
	for _, key := range keys {
		store.Delete(key)
		rest := key[1+8:]
		if len(rest) != ownerLen+types.NameCommitLength {
			continue
		}
		store.Delete(types.NameCommitKey(rest[:ownerLen], rest[ownerLen:]))
	}
}

// VerifyIdentityLinkProof checks that sig is the identity's signature over
// the link statement for linking identity to name.tld by owner (the bech32
// account address that sends the link) on this chain. Both the Msg server
// and the precompile link through it.
//
// Re-linking an identity that is active on this name (a label change, or a
// new RLN commitment) needs no proof: the identity already agreed to be
// linked to this name, and a transfer revokes it, so the agreement was with
// the current owner. An empty sig is accepted only then. Linking a new
// address, re-activating a revoked one and linking after a transfer need it.
func (k Keeper) VerifyIdentityLinkProof(ctx sdk.Context, owner, tld, name, identity string, sig []byte) error {
	// A malformed address is refused as such, before the signature check.
	if err := types.ValidateLinkedIdentityFields(identity, ""); err != nil {
		return err
	}
	if len(sig) == 0 {
		if existing, found := k.GetLinkedIdentityEntry(ctx, tld, name, identity); found && existing.Active {
			return nil
		}
		return types.ErrInvalidIdentityProof.Wrapf(
			"linking %s to %s.%s needs the identity's signature over the link statement", identity, name, tld,
		)
	}
	ctx.GasMeter().ConsumeGas(types.IdentityProofGas, "xid identity link proof")
	return types.VerifyIdentityLinkSignature(ctx.ChainID(), name, tld, owner, identity, sig)
}
