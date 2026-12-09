package keeper_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"github.com/cosmos/evm/x/xid/keeper"
	"github.com/cosmos/evm/x/xid/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// fakeStaking is a small validator set. Validators are held by pointer so a
// test can change one's status or power after attestations exist.
type fakeStaking struct {
	vals   []*stakingtypes.Validator
	byCons map[string]*stakingtypes.Validator
}

func (m *fakeStaking) GetAllValidators(context.Context) ([]stakingtypes.Validator, error) {
	out := make([]stakingtypes.Validator, 0, len(m.vals))
	for _, v := range m.vals {
		out = append(out, *v)
	}
	return out, nil
}

func (m *fakeStaking) GetValidatorByConsAddr(_ context.Context, cons sdk.ConsAddress) (stakingtypes.Validator, error) {
	v, ok := m.byCons[string(cons)]
	if !ok {
		return stakingtypes.Validator{}, errors.New("validator not found")
	}
	return *v, nil
}

type fakeValidator struct {
	val  *stakingtypes.Validator
	acc  sdk.AccAddress
	cons sdk.ConsAddress
}

func paddedBytes(tag string) []byte {
	bz := make([]byte, 20)
	copy(bz, tag)
	return bz
}

// add registers a bonded validator with the given consensus power.
func (m *fakeStaking) add(tag string, power int64) fakeValidator {
	operator := paddedBytes("op-" + tag)
	cons := sdk.ConsAddress(paddedBytes("cons-" + tag))
	v := &stakingtypes.Validator{
		OperatorAddress: sdk.ValAddress(operator).String(),
		Status:          stakingtypes.Bonded,
		Tokens:          sdk.TokensFromConsensusPower(power, sdk.DefaultPowerReduction),
	}
	if m.byCons == nil {
		m.byCons = map[string]*stakingtypes.Validator{}
	}
	m.vals = append(m.vals, v)
	m.byCons[string(cons)] = v
	return fakeValidator{val: v, acc: sdk.AccAddress(operator), cons: cons}
}

func newStakingKeeper(t *testing.T, staking types.StakingKeeper) (sdk.Context, keeper.Keeper) {
	t.Helper()
	encCfg := moduletestutil.MakeTestEncodingConfig()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	testCtx := testutil.DefaultContextWithDB(t, key, storetypes.NewTransientStoreKey("transient_test"))
	k := keeper.NewKeeper(encCfg.Codec, key, authtypes.NewModuleAddress("gov").String(), nil, nil, staking)
	return testCtx.Ctx, k
}

// signedAttestation is the entry PreBlocker records for a verified vote
// extension: keyed by the consensus address, with the power of that block.
func signedAttestation(v fakeValidator, digest string, height, power uint64) types.Attestation {
	return types.Attestation{
		ValidatorAddr:     v.cons.String(),
		ValidatorConsAddr: v.cons.String(),
		Digest:            digest,
		Signature:         "aabbcc",
		Height:            height,
		VotingPower:       power,
	}
}

// A validator that leaves the bonded set stops signing, so its last entry
// stays in the store with the power it had. That power used to be summed
// against the power bonded now, which could turn "not finalized" into
// "finalized" without anyone attesting.
func TestIsDigestFinalized_IgnoresPowerThatIsNoLongerBonded(t *testing.T) {
	staking := &fakeStaking{}
	e := staking.add("E", 40)
	a := staking.add("A", 20)
	b := staking.add("B", 20) // bonded, has not attested this digest yet
	staking.add("C", 20)      // bonded, never attests this digest

	ctx, k := newStakingKeeper(t, staking)
	digest := strings.Repeat("ab", 32)
	k.SetStateDigest(ctx, types.StateDigest{Digest: digest, Height: 100})

	// E (40) and A (20) attest: 60 of 100.
	k.RecordSignedAttestation(ctx, signedAttestation(e, digest, 100, 40))
	k.RecordSignedAttestation(ctx, signedAttestation(a, digest, 100, 20))
	require.False(t, k.IsDigestFinalized(ctx, digest), "60 of 100 is not above 2/3")

	// E is jailed. Bonded power is now 60, and only A (20) of it has attested.
	e.val.Status = stakingtypes.Unbonding
	k.RecordSignedAttestation(ctx, signedAttestation(a, digest, 150, 20))
	require.False(t, k.IsDigestFinalized(ctx, digest), "20 of 60 bonded power is not above 2/3")

	res, err := k.QueryAttestations(ctx, &types.QueryAttestationsRequest{Digest: digest})
	require.NoError(t, err)
	require.Equal(t, uint64(60), res.TotalVotingPower)
	require.False(t, res.Finalized)

	// With B's attestation, 40 of 60 is still not above 2/3. With C's it is.
	k.RecordSignedAttestation(ctx, signedAttestation(b, digest, 151, 20))
	require.False(t, k.IsDigestFinalized(ctx, digest))
	c := fakeValidator{cons: sdk.ConsAddress(paddedBytes("cons-C"))}
	k.RecordSignedAttestation(ctx, signedAttestation(c, digest, 151, 20))
	require.True(t, k.IsDigestFinalized(ctx, digest), "all 60 bonded power attested")

	// An entry does not count for more than its validator has now.
	a.val.Tokens = sdk.TokensFromConsensusPower(5, sdk.DefaultPowerReduction)
	staking.add("D", 40) // bonded power is now 5 + 20 + 20 + 40 = 85
	require.False(t, k.IsDigestFinalized(ctx, digest), "45 of 85 is not above 2/3, although the entries still say 60")
}

// MsgAttestStateDigest is keyed by the signer string. Bech32 also decodes the
// all-uppercase spelling of an address, so the same validator used to be
// stored and counted a second time under that spelling.
func TestAttestStateDigest_UppercaseSignerIsTheSameValidator(t *testing.T) {
	staking := &fakeStaking{}
	v := staking.add("V", 10)
	staking.add("W", 10) // bonded, did not commit the last block

	ctx, k := newStakingKeeper(t, staking)
	digest := strings.Repeat("cd", 32)
	k.SetStateDigest(ctx, types.StateDigest{Digest: digest, Height: 1})

	// BeginBlock records the consensus attestation of V.
	ctx = ctx.WithVoteInfos([]abci.VoteInfo{{
		Validator:   abci.Validator{Address: v.cons, Power: 10},
		BlockIdFlag: cmtproto.BlockIDFlagCommit,
	}})
	require.NoError(t, k.BeginBlock(ctx))
	require.Equal(t, uint64(1), k.GetAttestationCount(ctx, digest))
	require.False(t, k.IsDigestFinalized(ctx, digest), "1 of 2 bonded validators")

	lower := v.acc.String()
	upper := strings.ToUpper(lower)
	msg := &types.MsgAttestStateDigest{Signer: upper, Digest: digest, Signature: "x"}
	require.NoError(t, msg.ValidateBasic(), "the uppercase spelling is a valid signer string")
	require.Equal(t, v.acc, msg.GetSigners()[0])

	for _, signer := range []string{lower, upper} {
		_, err := k.AttestStateDigest(ctx, &types.MsgAttestStateDigest{Signer: signer, Digest: digest, Signature: "x"})
		require.ErrorIs(t, err, types.ErrAlreadyAttested, signer)
	}
	require.Equal(t, uint64(1), k.GetAttestationCount(ctx, digest))
	require.Len(t, k.GetAttestations(ctx, digest), 1)
	require.False(t, k.IsDigestFinalized(ctx, digest))
}

// A validator that attests by message first is stored under the canonical
// spelling, whatever spelling the message used.
func TestAttestStateDigest_StoresTheCanonicalSigner(t *testing.T) {
	staking := &fakeStaking{}
	v := staking.add("V", 10)
	ctx, k := newStakingKeeper(t, staking)
	digest := strings.Repeat("ef", 32)
	k.SetStateDigest(ctx, types.StateDigest{Digest: digest, Height: 1})

	_, err := k.AttestStateDigest(ctx, &types.MsgAttestStateDigest{Signer: strings.ToUpper(v.acc.String()), Digest: digest, Signature: "x"})
	require.NoError(t, err)
	atts := k.GetAttestations(ctx, digest)
	require.Len(t, atts, 1)
	require.Equal(t, v.acc.String(), atts[0].ValidatorAddr)
	require.True(t, k.HasAttestation(ctx, digest, v.acc.String()))
}

// The event of a stored attestation comes from SubmitAttestation itself, so
// the precompile's attestStateDigest emits it like MsgAttestStateDigest.
func TestSubmitAttestation_EmitsTheEvent(t *testing.T) {
	staking := &fakeStaking{}
	a := staking.add("A", 60)
	staking.add("B", 40)

	ctx, k := newStakingKeeper(t, staking)
	digest := strings.Repeat("ab", 32)
	k.SetStateDigest(ctx, types.StateDigest{Digest: digest, Height: 100})
	k.SetAttestationConfig(ctx, types.AttestationConfig{Enabled: true})

	submitted := func(events sdk.Events) []sdk.Event {
		var out []sdk.Event
		for _, ev := range events {
			if ev.Type == "xid_attestation_submitted" {
				out = append(out, ev)
			}
		}
		return out
	}

	// The keeper function both entry points call.
	ctx = ctx.WithEventManager(sdk.NewEventManager())
	msg := &types.MsgAttestStateDigest{Signer: strings.ToUpper(a.acc.String()), Digest: digest, Signature: "aabb"}
	require.NoError(t, k.SubmitAttestation(ctx, msg))
	events := submitted(ctx.EventManager().Events())
	require.Len(t, events, 1)
	for key, want := range map[string]string{
		"validator": a.acc.String(),
		"digest":    digest,
		"count":     "1",
		"finalized": "false",
	} {
		attr, ok := events[0].GetAttribute(key)
		require.True(t, ok, key)
		require.Equal(t, want, attr.Value, key)
	}

	// A refused attestation emits nothing, and the Msg handler adds no
	// second event.
	ctx = ctx.WithEventManager(sdk.NewEventManager())
	_, err := k.AttestStateDigest(ctx, msg)
	require.ErrorIs(t, err, types.ErrAlreadyAttested)
	require.Empty(t, submitted(ctx.EventManager().Events()))
}
