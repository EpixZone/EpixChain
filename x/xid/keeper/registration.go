package keeper

import (
	"github.com/cosmos/evm/x/xid/types"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// CalculateRegistrationFee calculates the fee for registering a name under a TLD
func (k Keeper) CalculateRegistrationFee(ctx sdk.Context, tld, name string) (sdk.Coin, error) {
	tldConfig, found := k.GetTLDConfig(ctx, tld)
	if !found {
		return sdk.Coin{}, errorsmod.Wrapf(types.ErrTLDNotFound, "TLD %q not found", tld)
	}

	params := k.GetParams(ctx)
	nameLen := uint32(len(name)) //nolint:gosec // G115

	// Find the matching price tier (tiers are sorted by max_length ascending)
	for _, tier := range tldConfig.PriceTiers {
		if nameLen <= tier.MaxLength {
			return sdk.NewCoin(params.FeeDenom, tier.Price), nil
		}
	}

	// If no tier matches, use the last tier (catch-all for longest names)
	if len(tldConfig.PriceTiers) > 0 {
		lastTier := tldConfig.PriceTiers[len(tldConfig.PriceTiers)-1]
		return sdk.NewCoin(params.FeeDenom, lastTier.Price), nil
	}

	return sdk.Coin{}, errorsmod.Wrapf(types.ErrInvalidPriceTier, "no price tiers configured for TLD %q", tld)
}

// RegisterNameRecord registers a new name under a TLD, charges the fee, and burns it.
//
// The name becomes the owner's primary name when they have none. primarySet
// reports that, so the caller can tell its clients; xid_primary_name_set is
// emitted here.
func (k Keeper) RegisterNameRecord(ctx sdk.Context, ownerAddr sdk.AccAddress, tld, name string) (primarySet bool, err error) {
	// Normalize
	name = types.NormalizeName(name)
	tld = types.NormalizeTLD(tld)

	// The owner keys hold 20 address bytes, so only a 20-byte address can own a name.
	if err := types.ValidateOwnerAddress(ownerAddr); err != nil {
		return false, err
	}

	// Validate name
	if err := types.ValidateName(name); err != nil {
		return false, err
	}

	// Validate name length against params
	params := k.GetParams(ctx)
	if uint32(len(name)) < params.MinNameLength { //nolint:gosec // G115
		return false, errorsmod.Wrapf(types.ErrInvalidName, "name must be at least %d characters", params.MinNameLength)
	}
	if uint32(len(name)) > params.MaxNameLength { //nolint:gosec // G115
		return false, errorsmod.Wrapf(types.ErrInvalidName, "name must be at most %d characters", params.MaxNameLength)
	}

	// Check TLD exists and is enabled
	tldConfig, found := k.GetTLDConfig(ctx, tld)
	if !found {
		return false, errorsmod.Wrapf(types.ErrTLDNotFound, "TLD %q not found", tld)
	}
	if !tldConfig.Enabled {
		return false, errorsmod.Wrapf(types.ErrTLDDisabled, "TLD %q is disabled", tld)
	}

	// Check name is not already taken
	if k.HasNameRecord(ctx, tld, name) {
		return false, errorsmod.Wrapf(types.ErrNameTaken, "%s.%s is already registered", name, tld)
	}

	// Calculate and charge the registration fee
	fee, err := k.CalculateRegistrationFee(ctx, tld, name)
	if err != nil {
		return false, err
	}

	feeCoins := sdk.NewCoins(fee)

	// Send fee from user to module account
	if err := k.bankKeeper.SendCoinsFromAccountToModule(ctx, ownerAddr, types.ModuleName, feeCoins); err != nil {
		return false, errorsmod.Wrapf(types.ErrInsufficientFee, "failed to charge registration fee: %s", err)
	}

	// Burn the fee
	if err := k.bankKeeper.BurnCoins(ctx, types.ModuleName, feeCoins); err != nil {
		return false, errorsmod.Wrap(err, "failed to burn registration fee")
	}

	// Store the name record
	record := types.NameRecord{
		Name:         name,
		Tld:          tld,
		Owner:        ownerAddr.String(),
		RegisteredAt: ctx.BlockHeight(),
	}
	k.SetNameRecord(ctx, record)

	// Set owner index for reverse lookups
	k.SetOwnerIndex(ctx, ownerAddr, tld, name)

	// Auto-set as primary name if the owner doesn't have one yet
	if _, _, hasPrimary := k.GetPrimaryNameEntry(ctx, ownerAddr); !hasPrimary {
		k.SetPrimaryNameEntry(ctx, ownerAddr, tld, name)
		primarySet = true
	}

	// Increment counters
	k.IncrementOwnerCount(ctx, ownerAddr)
	k.IncrementGlobalNameCount(ctx)
	k.IncrementTLDNameCount(ctx, tld)
	k.AddGlobalFeesBurned(ctx, fee.Amount)
	k.AddTLDFeesBurned(ctx, tld, fee.Amount)

	// Emit event
	ctx.EventManager().EmitEvents(sdk.Events{
		sdk.NewEvent(
			"xid_name_registered",
			sdk.NewAttribute("name", name),
			sdk.NewAttribute("tld", tld),
			sdk.NewAttribute("owner", ownerAddr.String()),
			sdk.NewAttribute("fee", fee.String()),
		),
	})
	if primarySet {
		k.EmitPrimaryNameSetEvent(ctx, ownerAddr, tld, name)
	}

	k.Logger(ctx).Info("name registered",
		"name", name+"."+tld,
		"owner", ownerAddr.String(),
		"fee", fee.String(),
	)

	return primarySet, nil
}

// NameTransfer reports what a transfer changed besides the owner.
type NameTransfer struct {
	// RevokedIdentities holds the addresses of the identities it revoked.
	RevokedIdentities []string
	// ContentRoot is the content root stored after revoking them. It is only
	// set when an identity was revoked.
	ContentRoot string
	// PrimaryCleared is set when the name was the previous owner's primary
	// name. That account has no primary name entry afterwards.
	PrimaryCleared bool
	// PrimarySet is set when the name became the new owner's primary name,
	// because they had none.
	PrimarySet bool
}

// TransferNameRecord transfers ownership of a name to a new address.
//
// The name's active linked identities are revoked on the way. They are keys
// of the previous owner, and an active identity may sign content as the name
// and holds a place in the RLN roster: without this they kept doing so for a
// name their owner had given away, and only the new owner could unlink them.
// Each one is revoked exactly as an unlink does it (the record stays, marked
// revoked at this height, and its RLN commitment is released), and the
// content root is stored again. The addresses stay bound to the name. The
// profile and DNS records are not touched: they travel with the name.
//
// A primary name follows the ownership: the name stops being the previous
// owner's primary name, and becomes the new owner's when they have none.
// xid_primary_name_set is emitted for each of the two changes, with an empty
// name and TLD for the previous owner.
//
// It returns what it changed, so the caller can tell its clients. The caller
// updates the name's leaf afterwards, as for every other write.
func (k Keeper) TransferNameRecord(ctx sdk.Context, currentOwner, newOwner sdk.AccAddress, tld, name string) (NameTransfer, error) {
	// Normalize
	name = types.NormalizeName(name)
	tld = types.NormalizeTLD(tld)

	// The owner keys hold 20 address bytes. A longer new owner would be
	// indexed, counted and set as primary under the 20-byte address its first
	// bytes spell, an account that never agreed to hold the name. The sender
	// is not checked, so a name already held by a longer address can leave it.
	if err := types.ValidateOwnerAddress(newOwner); err != nil {
		return NameTransfer{}, err
	}

	// Get the name record
	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return NameTransfer{}, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}

	// Verify ownership
	if record.Owner != currentOwner.String() {
		return NameTransfer{}, errorsmod.Wrapf(types.ErrNotOwner, "sender %s is not the owner of %s.%s", currentOwner, name, tld)
	}

	// Revoke the previous owner's active identities
	var transfer NameTransfer
	transfer.RevokedIdentities = k.revokeActiveLinkedIdentities(ctx, tld, name)
	if len(transfer.RevokedIdentities) > 0 {
		transfer.ContentRoot = k.RecomputeAndStoreContentRoot(ctx, tld, name)
	}

	// Update owner index
	k.DeleteOwnerIndex(ctx, currentOwner, tld, name)
	k.SetOwnerIndex(ctx, newOwner, tld, name)

	// Update owner counts
	if err := k.DecrementOwnerCount(ctx, currentOwner); err != nil {
		k.Logger(ctx).Error("owner count underflow during transfer", "owner", currentOwner, "error", err)
	}
	k.IncrementOwnerCount(ctx, newOwner)

	// If this was the old owner's primary name, clear it
	if pTld, pName, hasPrimary := k.GetPrimaryNameEntry(ctx, currentOwner); hasPrimary && pTld == tld && pName == name {
		k.DeletePrimaryNameEntry(ctx, currentOwner)
		transfer.PrimaryCleared = true
	}

	// Auto-set as primary for the new owner if they don't have one
	if _, _, hasPrimary := k.GetPrimaryNameEntry(ctx, newOwner); !hasPrimary {
		k.SetPrimaryNameEntry(ctx, newOwner, tld, name)
		transfer.PrimarySet = true
	}

	// Update the name record
	record.Owner = newOwner.String()
	k.SetNameRecord(ctx, record)

	// Emit event
	ctx.EventManager().EmitEvents(sdk.Events{
		sdk.NewEvent(
			"xid_name_transferred",
			sdk.NewAttribute("name", name),
			sdk.NewAttribute("tld", tld),
			sdk.NewAttribute("from", currentOwner.String()),
			sdk.NewAttribute("to", newOwner.String()),
		),
	})

	// The same events an unlink of each identity emits
	if len(transfer.RevokedIdentities) > 0 {
		k.EmitIdentitiesUnlinkedEvents(ctx, tld, name, transfer.RevokedIdentities, transfer.ContentRoot)
	}

	// The primary name changes, in the order they were made
	if transfer.PrimaryCleared {
		k.EmitPrimaryNameSetEvent(ctx, currentOwner, "", "")
	}
	if transfer.PrimarySet {
		k.EmitPrimaryNameSetEvent(ctx, newOwner, tld, name)
	}

	k.Logger(ctx).Info("name transferred",
		"name", name+"."+tld,
		"from", currentOwner.String(),
		"to", newOwner.String(),
		"revoked_identities", len(transfer.RevokedIdentities),
	)

	return transfer, nil
}
