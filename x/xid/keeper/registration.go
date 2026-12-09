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

// RegisterNameRecord registers a new name under a TLD, charges the fee, and burns it
func (k Keeper) RegisterNameRecord(ctx sdk.Context, ownerAddr sdk.AccAddress, tld, name string) error {
	// Normalize
	name = types.NormalizeName(name)
	tld = types.NormalizeTLD(tld)

	// The owner keys hold 20 address bytes, so only a 20-byte address can own a name.
	if err := types.ValidateOwnerAddress(ownerAddr); err != nil {
		return err
	}

	// Validate name
	if err := types.ValidateName(name); err != nil {
		return err
	}

	// Validate name length against params
	params := k.GetParams(ctx)
	if uint32(len(name)) < params.MinNameLength { //nolint:gosec // G115
		return errorsmod.Wrapf(types.ErrInvalidName, "name must be at least %d characters", params.MinNameLength)
	}
	if uint32(len(name)) > params.MaxNameLength { //nolint:gosec // G115
		return errorsmod.Wrapf(types.ErrInvalidName, "name must be at most %d characters", params.MaxNameLength)
	}

	// Check TLD exists and is enabled
	tldConfig, found := k.GetTLDConfig(ctx, tld)
	if !found {
		return errorsmod.Wrapf(types.ErrTLDNotFound, "TLD %q not found", tld)
	}
	if !tldConfig.Enabled {
		return errorsmod.Wrapf(types.ErrTLDDisabled, "TLD %q is disabled", tld)
	}

	// Check name is not already taken
	if k.HasNameRecord(ctx, tld, name) {
		return errorsmod.Wrapf(types.ErrNameTaken, "%s.%s is already registered", name, tld)
	}

	// Calculate and charge the registration fee
	fee, err := k.CalculateRegistrationFee(ctx, tld, name)
	if err != nil {
		return err
	}

	feeCoins := sdk.NewCoins(fee)

	// Send fee from user to module account
	if err := k.bankKeeper.SendCoinsFromAccountToModule(ctx, ownerAddr, types.ModuleName, feeCoins); err != nil {
		return errorsmod.Wrapf(types.ErrInsufficientFee, "failed to charge registration fee: %s", err)
	}

	// Burn the fee
	if err := k.bankKeeper.BurnCoins(ctx, types.ModuleName, feeCoins); err != nil {
		return errorsmod.Wrap(err, "failed to burn registration fee")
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

	k.Logger(ctx).Info("name registered",
		"name", name+"."+tld,
		"owner", ownerAddr.String(),
		"fee", fee.String(),
	)

	return nil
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
// It returns the addresses of the identities it revoked. The caller updates
// the name's leaf afterwards, as for every other write.
func (k Keeper) TransferNameRecord(ctx sdk.Context, currentOwner, newOwner sdk.AccAddress, tld, name string) ([]string, error) {
	// Normalize
	name = types.NormalizeName(name)
	tld = types.NormalizeTLD(tld)

	// The owner keys hold 20 address bytes. A longer new owner would be
	// indexed, counted and set as primary under the 20-byte address its first
	// bytes spell, an account that never agreed to hold the name. The sender
	// is not checked, so a name already held by a longer address can leave it.
	if err := types.ValidateOwnerAddress(newOwner); err != nil {
		return nil, err
	}

	// Get the name record
	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}

	// Verify ownership
	if record.Owner != currentOwner.String() {
		return nil, errorsmod.Wrapf(types.ErrNotOwner, "sender %s is not the owner of %s.%s", currentOwner, name, tld)
	}

	// Revoke the previous owner's active identities
	revoked := k.revokeActiveLinkedIdentities(ctx, tld, name)
	var newContentRoot string
	if len(revoked) > 0 {
		newContentRoot = k.RecomputeAndStoreContentRoot(ctx, tld, name)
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
	}

	// Auto-set as primary for the new owner if they don't have one
	if _, _, hasPrimary := k.GetPrimaryNameEntry(ctx, newOwner); !hasPrimary {
		k.SetPrimaryNameEntry(ctx, newOwner, tld, name)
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
	if len(revoked) > 0 {
		events := make(sdk.Events, 0, len(revoked)+1)
		for _, address := range revoked {
			events = append(events, sdk.NewEvent(
				"xid_identity_unlinked",
				sdk.NewAttribute("name", name+"."+tld),
				sdk.NewAttribute("address", address),
			))
		}
		events = append(events, sdk.NewEvent(
			"xid_content_root_updated",
			sdk.NewAttribute("name", name+"."+tld),
			sdk.NewAttribute("root", newContentRoot),
		))
		ctx.EventManager().EmitEvents(events)
	}

	k.Logger(ctx).Info("name transferred",
		"name", name+"."+tld,
		"from", currentOwner.String(),
		"to", newOwner.String(),
		"revoked_identities", len(revoked),
	)

	return revoked, nil
}
