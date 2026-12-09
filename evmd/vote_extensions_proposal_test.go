package evmd

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"
	"github.com/cometbft/cometbft/crypto/ed25519"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	cmttypes "github.com/cometbft/cometbft/types"

	testconstants "github.com/cosmos/evm/testutil/constants"
	"github.com/cosmos/evm/testutil/integration/evm/network"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	xidtypes "github.com/cosmos/evm/x/xid/types"

	sdkmath "cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	slashingtypes "github.com/cosmos/cosmos-sdk/x/slashing/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// vepBaseTime is the genesis time of the test chains. Block h has the time
// vepBlockTime(h).
const vepBaseTime = int64(1_800_000_000)

func vepBlockTime(height int64) time.Time {
	return time.Unix(vepBaseTime+6*height, 0).UTC()
}

// vepKeys returns n fixed consensus keys. Nodes built from the same keys
// start from the same genesis.
func vepKeys(n int) []ed25519.PrivKey {
	keys := make([]ed25519.PrivKey, n)
	for i := range keys {
		keys[i] = ed25519.GenPrivKeyFromSecret([]byte{'v', 'e', 'p', byte(i)})
	}
	return keys
}

// vepNode is one node of a test chain and the validator keys of that chain,
// in validator set order (the order of the votes in a commit).
type vepNode struct {
	app     *EVMD
	chainID string
	keys    []ed25519.PrivKey
	valSet  *cmttypes.ValidatorSet
	digest  string
}

// vepNewNode builds a node whose genesis has one bonded validator of power 1
// per key, slashing signing info for each of them (as validators created by a
// gentx have) and vote extensions enabled from height 1. Every call with the
// same keys gives the same genesis state.
func vepNewNode(t *testing.T, keys []ed25519.PrivKey) *vepNode {
	t.Helper()
	configurator := evmtypes.NewEVMConfigurator()
	configurator.ResetTestConfig()
	t.Cleanup(configurator.ResetTestConfig)

	chainID := testconstants.ExampleChainID
	vals := make([]*cmttypes.Validator, len(keys))
	for i, key := range keys {
		vals[i] = cmttypes.NewValidator(key.PubKey(), 1)
	}
	valSet := cmttypes.NewValidatorSet(vals)

	sender := secp256k1.GenPrivKeyFromSecret([]byte("vep sender"))
	acc := authtypes.NewBaseAccount(sender.PubKey().Address().Bytes(), sender.PubKey(), 0, 0)
	balance := banktypes.Balance{
		Address: acc.GetAddress().String(),
		Coins:   sdk.NewCoins(sdk.NewCoin(evmtypes.DefaultEVMExtendedDenom, sdkmath.NewInt(100000000000000))),
	}

	// The same steps as SetupWithGenesisValSet, with three additions: the
	// bonded pool holds the stake of every validator (the SDK helper funds it
	// for one), every validator has slashing signing info, and vote
	// extensions are enabled.
	app, genesisState := setup(true, 5, chainID.ChainID, chainID.EVMChainID)
	genesisState, err := simtestutil.GenesisStateWithValSet(app.AppCodec(), genesisState, valSet, []authtypes.GenesisAccount{acc}, balance)
	require.NoError(t, err)

	var bankGenesis banktypes.GenesisState
	app.AppCodec().MustUnmarshalJSON(genesisState[banktypes.ModuleName], &bankGenesis)
	bondedPool := authtypes.NewModuleAddress(stakingtypes.BondedPoolName).String()
	for i := range bankGenesis.Balances {
		if bankGenesis.Balances[i].Address == bondedPool {
			bankGenesis.Balances[i].Coins = sdk.NewCoins(sdk.NewCoin(sdk.DefaultBondDenom, sdk.DefaultPowerReduction.MulRaw(int64(len(keys)))))
		}
	}
	bankGenesis.DenomMetadata = network.GenerateBankGenesisMetadata(chainID.EVMChainID)
	genesisState[banktypes.ModuleName] = app.AppCodec().MustMarshalJSON(&bankGenesis)

	var evmGenesis evmtypes.GenesisState
	app.AppCodec().MustUnmarshalJSON(genesisState[evmtypes.ModuleName], &evmGenesis)
	evmGenesis.Params.EvmDenom = testconstants.ChainsCoinInfo[chainID.EVMChainID].Denom
	genesisState[evmtypes.ModuleName] = app.AppCodec().MustMarshalJSON(&evmGenesis)

	var slashingGenesis slashingtypes.GenesisState
	app.AppCodec().MustUnmarshalJSON(genesisState[slashingtypes.ModuleName], &slashingGenesis)
	for _, val := range valSet.Validators {
		consAddr := sdk.ConsAddress(val.Address).String()
		slashingGenesis.SigningInfos = append(slashingGenesis.SigningInfos, slashingtypes.SigningInfo{
			Address:              consAddr,
			ValidatorSigningInfo: slashingtypes.ValidatorSigningInfo{Address: consAddr, JailedUntil: time.Unix(0, 0).UTC()},
		})
	}
	genesisState[slashingtypes.ModuleName] = app.AppCodec().MustMarshalJSON(&slashingGenesis)

	stateBytes, err := json.Marshal(genesisState)
	require.NoError(t, err)

	cp := *simtestutil.DefaultConsensusParams
	cp.Abci = &cmtproto.ABCIParams{VoteExtensionsEnableHeight: 1}
	_, err = app.InitChain(&abci.RequestInitChain{
		Time:            time.Unix(vepBaseTime, 0).UTC(),
		ChainId:         chainID.ChainID,
		ConsensusParams: &cp,
		Validators:      []abci.ValidatorUpdate{},
		AppStateBytes:   stateBytes,
	})
	require.NoError(t, err)

	node := &vepNode{app: app, chainID: chainID.ChainID, valSet: valSet}
	for _, val := range valSet.Validators {
		for _, key := range keys {
			if bytes.Equal(key.PubKey().Address(), val.Address) {
				node.keys = append(node.keys, key)
			}
		}
	}
	require.Len(t, node.keys, len(keys))

	sd, found := app.XIDKeeper.GetStateDigest(node.ctxAt(1))
	require.True(t, found, "genesis stores an xID state digest")
	require.NotEmpty(t, sd.Digest)
	node.digest = sd.Digest
	return node
}

// ctxAt returns a context for a block at the given height on top of the
// state the node has not committed yet. Only valid before the first Commit.
func (n *vepNode) ctxAt(height int64) sdk.Context {
	return n.app.NewContextLegacy(false, cmtproto.Header{Height: height, ChainID: n.chainID, Time: vepBlockTime(height)})
}

// committedCtx returns a context for a block at the given height on top of
// the committed state.
func (n *vepNode) committedCtx(height int64) sdk.Context {
	return n.app.NewUncachedContext(false, cmtproto.Header{Height: height, ChainID: n.chainID, Time: vepBlockTime(height)})
}

func vepConsAddr(key ed25519.PrivKey) string {
	return sdk.ConsAddress(key.PubKey().Address()).String()
}

// vepExtension is the extension an honest validator signs at signedHeight for
// the digest.
func vepExtension(t *testing.T, digest string, signedHeight int64, blockTime int64) []byte {
	t.Helper()
	ext := xidtypes.AttestationVoteExtension{Height: uint64(signedHeight), BlockTime: blockTime, Digest: digest}
	bz, err := ext.Marshal()
	require.NoError(t, err)
	return bz
}

// vepPaddedExtension is vepExtension with junk in the unused signature field,
// so that it is exactly size bytes long.
func vepPaddedExtension(t *testing.T, digest string, signedHeight int64, blockTime int64, size int) []byte {
	t.Helper()
	ext := xidtypes.AttestationVoteExtension{Height: uint64(signedHeight), BlockTime: blockTime, Digest: digest}
	// A string field costs one tag byte, the length as a varint of one to
	// four bytes here, and the string.
	unpadded := ext.Size()
	for lenBytes := 1; lenBytes <= 4 && ext.Size() != size; lenBytes++ {
		ext.Signature = strings.Repeat("A", size-unpadded-1-lenBytes)
	}
	bz, err := ext.Marshal()
	require.NoError(t, err)
	require.Len(t, bz, size)
	return bz
}

// vote returns the commit entry of a validator for the extension, signed the
// way CometBFT signs a vote extension at signedHeight, round 0.
func (n *vepNode) vote(t *testing.T, key ed25519.PrivKey, extension []byte, signedHeight int64) abci.ExtendedVoteInfo {
	t.Helper()
	signBytes, err := canonicalVoteExtSignBytes(extension, signedHeight, 0, n.chainID)
	require.NoError(t, err)
	sig, err := key.Sign(signBytes)
	require.NoError(t, err)
	return abci.ExtendedVoteInfo{
		Validator:          abci.Validator{Address: key.PubKey().Address(), Power: 1},
		VoteExtension:      extension,
		ExtensionSignature: sig,
		BlockIdFlag:        cmtproto.BlockIDFlagCommit,
	}
}

// timedVote is vote for an honest extension with the given block time.
func (n *vepNode) timedVote(t *testing.T, key ed25519.PrivKey, signedHeight int64, blockTime int64) abci.ExtendedVoteInfo {
	t.Helper()
	return n.vote(t, key, vepExtension(t, n.digest, signedHeight, blockTime), signedHeight)
}

// honestCommit is the extended commit of signedHeight an honest proposer
// holds: one vote per validator, in validator set order, all with the block
// time of signedHeight.
func (n *vepNode) honestCommit(t *testing.T, signedHeight int64) abci.ExtendedCommitInfo {
	t.Helper()
	ec := abci.ExtendedCommitInfo{}
	for _, key := range n.keys {
		ec.Votes = append(ec.Votes, n.timedVote(t, key, signedHeight, vepBlockTime(signedHeight).Unix()))
	}
	return ec
}

// vepLastCommit is the commit CometBFT hands to ProcessProposal and
// FinalizeBlock for an extended commit: the same votes without the
// extensions.
func vepLastCommit(ec abci.ExtendedCommitInfo) abci.CommitInfo {
	last := abci.CommitInfo{Round: ec.Round}
	for _, vote := range ec.Votes {
		last.Votes = append(last.Votes, abci.VoteInfo{Validator: vote.Validator, BlockIdFlag: vote.BlockIdFlag})
	}
	return last
}

func vepMarshalCommit(t *testing.T, votes ...abci.ExtendedVoteInfo) []byte {
	t.Helper()
	ec := abci.ExtendedCommitInfo{Votes: votes}
	bz, err := ec.Marshal()
	require.NoError(t, err)
	return bz
}

// signedAttestations returns the attestations recorded from vote extensions
// for the node's digest, by validator consensus address. The count-only
// entries EndBlock writes carry no voting power and are left out.
func (n *vepNode) signedAttestations(ctx sdk.Context) map[string]xidtypes.Attestation {
	ctx = ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
	signed := map[string]xidtypes.Attestation{}
	for _, att := range n.app.XIDKeeper.GetAttestations(ctx, n.digest) {
		if att.VotingPower > 0 {
			signed[att.ValidatorConsAddr] = att
		}
	}
	return signed
}

// vepOutcome is what PreBlocker stored for the node's digest. It is
// comparable, so equal outcomes mean equal state.
type vepOutcome struct {
	blockTime int64
	hasTime   bool
	signed    string
}

func (n *vepNode) outcome(ctx sdk.Context) vepOutcome {
	ctx = ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
	out := vepOutcome{}
	out.blockTime, out.hasTime = n.app.XIDKeeper.GetDigestBlockTime(ctx, n.digest)
	for _, att := range n.app.XIDKeeper.GetAttestations(ctx, n.digest) {
		if att.VotingPower > 0 {
			out.signed += fmt.Sprintf("%s:%s:%x:%d;", att.ValidatorConsAddr, att.Signature, att.VoteExtension, att.VotingPower)
		}
	}
	return out
}

// preBlock runs PreBlocker for a block whose tx[0] is tx0 on a copy of ctx
// and returns the copy, so the caller can read what was stored.
func (n *vepNode) preBlock(t *testing.T, ctx sdk.Context, tx0 []byte) sdk.Context {
	t.Helper()
	cctx, _ := ctx.CacheContext()
	require.NotPanics(t, func() {
		_, err := n.app.PreBlocker(cctx, &abci.RequestFinalizeBlock{Height: ctx.BlockHeight(), Txs: [][]byte{tx0}})
		require.NoError(t, err)
	})
	return cctx
}

var (
	vepBlock1Hash = []byte("vep block 1 hash, 32 bytes long.")
	vepBlock2Hash = []byte("vep block 2 hash, 32 bytes long.")
)

// commitBlock1 finalizes and commits block 1, which has no last commit and so
// no injected tx[0].
func (n *vepNode) commitBlock1(t *testing.T) []byte {
	t.Helper()
	res, err := n.app.FinalizeBlock(&abci.RequestFinalizeBlock{
		Height:             1,
		Time:               vepBlockTime(1),
		Hash:               vepBlock1Hash,
		NextValidatorsHash: n.valSet.Hash(),
		ProposerAddress:    n.valSet.Validators[0].Address,
	})
	require.NoError(t, err)
	_, err = n.app.Commit()
	require.NoError(t, err)

	sd, found := n.app.XIDKeeper.GetStateDigest(n.committedCtx(2))
	require.True(t, found)
	require.Equal(t, n.digest, sd.Digest, "block 1 does not change the xID digest")
	return res.AppHash
}

// prepareBlock2 asks the app, as the proposer of block 2, for the block's
// transactions.
func (n *vepNode) prepareBlock2(t *testing.T, local abci.ExtendedCommitInfo, maxTxBytes int64) [][]byte {
	t.Helper()
	resp, err := n.app.PrepareProposal(&abci.RequestPrepareProposal{
		Height:             2,
		Time:               vepBlockTime(2),
		MaxTxBytes:         maxTxBytes,
		LocalLastCommit:    local,
		NextValidatorsHash: n.valSet.Hash(),
		ProposerAddress:    n.valSet.Validators[0].Address,
	})
	require.NoError(t, err)
	return resp.Txs
}

// processBlock2 asks the app, as a validator, whether a proposed block 2 is
// acceptable.
func (n *vepNode) processBlock2(t *testing.T, txs [][]byte, last abci.CommitInfo) abci.ResponseProcessProposal_ProposalStatus {
	t.Helper()
	resp, err := n.app.ProcessProposal(&abci.RequestProcessProposal{
		Height:             2,
		Time:               vepBlockTime(2),
		Hash:               vepBlock2Hash,
		Txs:                txs,
		ProposedLastCommit: last,
		NextValidatorsHash: n.valSet.Hash(),
		ProposerAddress:    n.valSet.Validators[0].Address,
	})
	require.NoError(t, err)
	return resp.Status
}

// finalizeBlock2 executes and commits block 2 and returns its app hash.
func (n *vepNode) finalizeBlock2(t *testing.T, txs [][]byte, last abci.CommitInfo) []byte {
	t.Helper()
	res, err := n.app.FinalizeBlock(&abci.RequestFinalizeBlock{
		Height:             2,
		Time:               vepBlockTime(2),
		Hash:               vepBlock2Hash,
		Txs:                txs,
		DecidedLastCommit:  last,
		NextValidatorsHash: n.valSet.Hash(),
		ProposerAddress:    n.valSet.Validators[0].Address,
	})
	require.NoError(t, err)
	_, err = n.app.Commit()
	require.NoError(t, err)
	return res.AppHash
}

// A vote in tx[0] whose validator address is longer than 255 bytes makes the
// staking lookup panic. tx[0] is written by the proposer alone, so such a
// vote must be turned away by ProcessProposal, and PreBlocker and
// FinalizeBlock must get past it without panicking.
func TestInjectedCommitWithLongValidatorAddress(t *testing.T) {
	n := vepNewNode(t, vepKeys(1))

	// No key is needed to build it: the address is arbitrary, the digest is
	// public and the signature is never reached.
	forged := func(signedHeight int64, addrLen int) []byte {
		return vepMarshalCommit(t, abci.ExtendedVoteInfo{
			Validator:          abci.Validator{Address: bytes.Repeat([]byte{0xAA}, addrLen), Power: 1},
			VoteExtension:      vepExtension(t, n.digest, signedHeight, vepBlockTime(signedHeight).Unix()),
			ExtensionSignature: []byte{1},
			BlockIdFlag:        cmtproto.BlockIDFlagCommit,
		})
	}

	ctx := n.ctxAt(7)
	for _, addrLen := range []int{0, 19, 21, 255, 256, 4096} {
		tx0 := forged(6, addrLen)
		stored := n.outcome(n.preBlock(t, ctx, tx0))
		require.Equal(t, vepOutcome{}, stored, "a vote with a %d byte address stores nothing", addrLen)

		// The vote is skipped before the staking lookup. It does not take the
		// recover around this step to survive it.
		cctx, _ := ctx.CacheContext()
		require.NotPanics(t, func() { n.app.recordXidVoteExtensions(cctx, [][]byte{tx0}) }, "address length %d", addrLen)
	}

	n.commitBlock1(t)
	last := vepLastCommit(n.honestCommit(t, 1))
	txs := [][]byte{forged(1, 256)}
	require.Equal(t, abci.ResponseProcessProposal_REJECT, n.processBlock2(t, txs, last))

	// A node that has to execute the block anyway (block sync, replay) gets
	// through it.
	require.NotPanics(t, func() { n.finalizeBlock2(t, txs, last) })
	require.Equal(t, vepOutcome{}, n.outcome(n.committedCtx(3)))
}

// A validator listed more than once in tx[0] adds its power once. Here one
// validator is listed three times with its own block time: counted per entry
// it would outweigh the two validators that agree with each other.
func TestRepeatedValidatorVoteCountsOnce(t *testing.T) {
	n := vepNewNode(t, vepKeys(3))
	ctx := n.ctxAt(7)

	const agreed, lone = vepBaseTime + 20, vepBaseTime + 10
	repeated := n.timedVote(t, n.keys[2], 6, lone)
	tx0 := vepMarshalCommit(t,
		repeated,
		n.timedVote(t, n.keys[0], 6, agreed),
		repeated,
		n.timedVote(t, n.keys[1], 6, agreed),
		repeated,
	)

	outcomes := map[vepOutcome]int{}
	for i := 0; i < 50; i++ {
		cctx := n.preBlock(t, ctx, tx0)
		outcomes[n.outcome(cctx)]++

		bt, found := n.app.XIDKeeper.GetDigestBlockTime(cctx, n.digest)
		require.True(t, found)
		require.Equal(t, int64(agreed), bt, "the block time two validators signed wins over one validator listed three times")
		signed := n.signedAttestations(cctx)
		require.Len(t, signed, 2)
		require.Contains(t, signed, vepConsAddr(n.keys[0]))
		require.Contains(t, signed, vepConsAddr(n.keys[1]))
	}
	require.Len(t, outcomes, 1)

	// Listed with several block times, a validator still counts once, with
	// the first of its entries: the two entries below do not add up against
	// each other or tie.
	tx0 = vepMarshalCommit(t,
		n.timedVote(t, n.keys[2], 6, lone),
		n.timedVote(t, n.keys[2], 6, lone+1),
		n.timedVote(t, n.keys[2], 6, lone+2),
	)
	for i := 0; i < 50; i++ {
		cctx := n.preBlock(t, ctx, tx0)
		bt, found := n.app.XIDKeeper.GetDigestBlockTime(cctx, n.digest)
		require.True(t, found)
		require.Equal(t, int64(lone), bt)
		signed := n.signedAttestations(cctx)
		require.Len(t, signed, 1)
		require.Equal(t, hex.EncodeToString(repeated.ExtensionSignature), signed[vepConsAddr(n.keys[2])].Signature)
	}
}

// When two block times have the same power behind them, the earliest one is
// stored, whatever the order of the votes and on every run. The choice must
// not follow Go's map iteration order, which differs from node to node.
func TestTiedBlockTimesResolveToEarliest(t *testing.T) {
	n := vepNewNode(t, vepKeys(2))
	ctx := n.ctxAt(7)

	const early, late = vepBaseTime + 10, vepBaseTime + 20
	earlyVote := n.timedVote(t, n.keys[0], 6, early)
	lateVote := n.timedVote(t, n.keys[1], 6, late)

	for name, tx0 := range map[string][]byte{
		"late vote first":  vepMarshalCommit(t, lateVote, earlyVote),
		"early vote first": vepMarshalCommit(t, earlyVote, lateVote),
	} {
		for i := 0; i < 100; i++ {
			cctx := n.preBlock(t, ctx, tx0)
			bt, found := n.app.XIDKeeper.GetDigestBlockTime(cctx, n.digest)
			require.True(t, found, name)
			require.Equal(t, int64(early), bt, "%s, run %d", name, i)
			signed := n.signedAttestations(cctx)
			require.Len(t, signed, 1, name)
			require.Contains(t, signed, vepConsAddr(n.keys[0]), name)
		}
	}
}

// The tie rule does not replace the majority rule: a block time with more
// power behind it wins over an earlier one.
func TestBlockTimeWithMostPowerWinsOverEarlierOne(t *testing.T) {
	n := vepNewNode(t, vepKeys(3))
	ctx := n.ctxAt(7)

	const early, late = vepBaseTime + 10, vepBaseTime + 20
	tx0 := vepMarshalCommit(t,
		n.timedVote(t, n.keys[0], 6, early),
		n.timedVote(t, n.keys[1], 6, late),
		n.timedVote(t, n.keys[2], 6, late),
	)
	for i := 0; i < 20; i++ {
		cctx := n.preBlock(t, ctx, tx0)
		bt, found := n.app.XIDKeeper.GetDigestBlockTime(cctx, n.digest)
		require.True(t, found)
		require.Equal(t, int64(late), bt)
		signed := n.signedAttestations(cctx)
		require.Len(t, signed, 2)
		require.NotContains(t, signed, vepConsAddr(n.keys[0]))
	}
}

// Nodes that start from the same genesis and execute the same block end with
// the same state, also when tx[0] of that block is crafted: one validator
// listed eight times with eight block times, and a second validator with a
// ninth. Counted per entry that is nine block times with equal power.
func TestCraftedInjectedCommitGivesSameStateOnEveryNode(t *testing.T) {
	const (
		nodes       = 4
		runsPerNode = 25
		tieTime     = vepBaseTime + 50
	)
	keys := vepKeys(3)

	var crafted []byte
	block1Hashes := map[string]int{}
	block2Hashes := map[string]int{}
	outcomes := map[vepOutcome]int{}
	var winner string
	for i := 0; i < nodes; i++ {
		n := vepNewNode(t, keys)
		block1Hashes[hex.EncodeToString(n.commitBlock1(t))]++

		var votes []abci.ExtendedVoteInfo
		for j := int64(0); j < 8; j++ {
			votes = append(votes, n.timedVote(t, n.keys[0], 1, vepBaseTime+100-j))
		}
		votes = append(votes, n.timedVote(t, n.keys[1], 1, tieTime))
		tx0 := vepMarshalCommit(t, votes...)
		if i == 0 {
			crafted = tx0
		}
		require.Equal(t, crafted, tx0, "every node is given the same block")
		winner = vepConsAddr(n.keys[1])

		// The same block executed many times on this node's state.
		ctx := n.committedCtx(2)
		for r := 0; r < runsPerNode; r++ {
			outcomes[n.outcome(n.preBlock(t, ctx, tx0))]++
		}

		// And once for real, through FinalizeBlock and Commit. ProcessProposal
		// turns this block away, but a node must not depend on that.
		last := vepLastCommit(n.honestCommit(t, 1))
		require.Equal(t, abci.ResponseProcessProposal_REJECT, n.processBlock2(t, [][]byte{tx0}, last))
		block2Hashes[hex.EncodeToString(n.finalizeBlock2(t, [][]byte{tx0}, last))]++
		outcomes[n.outcome(n.committedCtx(3))]++
	}

	require.Len(t, block1Hashes, 1, "the nodes agree before the crafted block")
	require.Len(t, outcomes, 1, "every run on every node stored the same block time and attestations")
	require.Len(t, block2Hashes, 1, "every node has the same app hash after the crafted block")
	for out := range outcomes {
		// The repeated validator counts once, which leaves a real tie with
		// the second validator. The second validator's block time is earlier.
		require.True(t, out.hasTime)
		require.Equal(t, int64(tieTime), out.blockTime)
		require.Equal(t, 1, strings.Count(out.signed, ";"))
		require.True(t, strings.HasPrefix(out.signed, winner+":"))
	}
}

// ProcessProposal accepts tx[0] only when it is the extended form of the
// proposed last commit, which CometBFT itself checks, and hands the other
// transactions to the EVM mempool's ProcessProposal.
func TestProcessProposalChecksInjectedCommit(t *testing.T) {
	n := vepNewNode(t, vepKeys(4))
	require.NotNil(t, n.app.evmProcessProposal, "the test app runs the EVM mempool")
	n.commitBlock1(t)

	const maxTxBytes = 100_000
	honest := n.honestCommit(t, 1)
	last := vepLastCommit(honest)
	honestTx0 := vepMarshalCommit(t, honest.Votes...)

	// changed returns tx[0] for the honest commit after edit was applied.
	changed := func(edit func(ec *abci.ExtendedCommitInfo)) []byte {
		ec := abci.ExtendedCommitInfo{Round: honest.Round, Votes: append([]abci.ExtendedVoteInfo(nil), honest.Votes...)}
		edit(&ec)
		bz, err := ec.Marshal()
		require.NoError(t, err)
		return bz
	}

	// The honest commit followed by a field ExtendedCommitInfo does not have
	// (number 15, length delimited). It still decodes to the honest commit.
	padded := append([]byte{}, honestTx0...)
	padded = append(padded, 0x7a)
	padded = binary.AppendUvarint(padded, 8192)
	padded = append(padded, make([]byte, 8192)...)
	require.NoError(t, new(abci.ExtendedCommitInfo).Unmarshal(padded))
	require.Greater(t, len(padded), maxInjectedCommitBytes(len(last.Votes)))

	// What a proposer holds when one validator signed a 1 MB extension.
	oversized := abci.ExtendedCommitInfo{Votes: append([]abci.ExtendedVoteInfo(nil), honest.Votes...)}
	oversized.Votes[1] = n.vote(t, n.keys[1], vepPaddedExtension(t, n.digest, 1, vepBlockTime(1).Unix(), 1_000_000), 1)

	// A commit in which one validator did not vote.
	withAbsent := abci.ExtendedCommitInfo{Votes: append([]abci.ExtendedVoteInfo(nil), honest.Votes...)}
	withAbsent.Votes[2] = abci.ExtendedVoteInfo{Validator: honest.Votes[2].Validator, BlockIdFlag: cmtproto.BlockIDFlagAbsent}

	undecodable := bytes.Repeat([]byte{0xff}, 40)

	rejected := []struct {
		name string
		txs  [][]byte
		// reason is part of the error for tx[0]. Empty when tx[0] is absent
		// or fine and the proposal is turned away for another reason.
		reason string
	}{
		{"no transactions at all", nil, ""},
		{"tx[0] does not decode", [][]byte{undecodable}, "does not decode"},
		{"another round", [][]byte{changed(func(ec *abci.ExtendedCommitInfo) { ec.Round = 1 })}, "round 1 does not match"},
		{"a vote left out", [][]byte{changed(func(ec *abci.ExtendedCommitInfo) { ec.Votes = ec.Votes[:3] })}, "has 3 votes"},
		{"a vote added", [][]byte{changed(func(ec *abci.ExtendedCommitInfo) { ec.Votes = append(ec.Votes, ec.Votes[0]) })}, "has 5 votes"},
		{"votes in another order", [][]byte{changed(func(ec *abci.ExtendedCommitInfo) { ec.Votes[0], ec.Votes[1] = ec.Votes[1], ec.Votes[0] })}, "vote 0 is from"},
		{"a validator listed twice in place of another", [][]byte{changed(func(ec *abci.ExtendedCommitInfo) { ec.Votes[1] = ec.Votes[0] })}, "vote 1 is from"},
		{"a validator that is not in the commit", [][]byte{changed(func(ec *abci.ExtendedCommitInfo) {
			ec.Votes[2].Validator.Address = bytes.Repeat([]byte{0xAA}, 20)
		})}, "vote 2 is from"},
		{"a 256 byte validator address", [][]byte{changed(func(ec *abci.ExtendedCommitInfo) {
			ec.Votes[2].Validator.Address = bytes.Repeat([]byte{0xAA}, 256)
		})}, "vote 2 has a 256 byte validator address"},
		{"another voting power", [][]byte{changed(func(ec *abci.ExtendedCommitInfo) { ec.Votes[0].Validator.Power = 1000 })}, "vote 0 has power 1000"},
		{"an extension one byte over the limit", [][]byte{changed(func(ec *abci.ExtendedCommitInfo) {
			ec.Votes[3].VoteExtension = make([]byte, maxVoteExtensionBytes+1)
		})}, "vote 3 has a 1025 byte extension"},
		{"a signature one byte over the limit", [][]byte{changed(func(ec *abci.ExtendedCommitInfo) {
			ec.Votes[3].ExtensionSignature = make([]byte, maxExtensionSignatureBytes+1)
		})}, "vote 3 has a 129 byte extension signature"},
		{"padding after the commit", [][]byte{padded}, "over the limit"},
		{"a 1 MB extension injected as it is", [][]byte{vepMarshalCommit(t, oversized.Votes...)}, "over the limit"},
		{"a later transaction that does not decode", [][]byte{honestTx0, undecodable}, ""},
	}
	for _, tc := range rejected {
		t.Run("reject "+tc.name, func(t *testing.T) {
			switch {
			case tc.reason != "":
				require.ErrorContains(t, validateInjectedCommit(tc.txs[0], last), tc.reason)
			case len(tc.txs) > 0:
				require.NoError(t, validateInjectedCommit(tc.txs[0], last))
			}
			require.Equal(t, abci.ResponseProcessProposal_REJECT, n.processBlock2(t, tc.txs, last))
		})
	}

	accepted := []struct {
		name string
		txs  [][]byte
		last abci.CommitInfo
	}{
		{"the block PrepareProposal built", n.prepareBlock2(t, honest, maxTxBytes), last},
		{"an extension and a signature at the limits", [][]byte{changed(func(ec *abci.ExtendedCommitInfo) {
			ec.Votes[3].VoteExtension = make([]byte, maxVoteExtensionBytes)
			ec.Votes[3].ExtensionSignature = make([]byte, maxExtensionSignatureBytes)
		})}, last},
		{"the block PrepareProposal built with a validator absent", n.prepareBlock2(t, withAbsent, maxTxBytes), vepLastCommit(withAbsent)},
		{"the block PrepareProposal built from a commit with a 1 MB extension", n.prepareBlock2(t, oversized, maxTxBytes), vepLastCommit(oversized)},
	}
	for _, tc := range accepted {
		t.Run("accept "+tc.name, func(t *testing.T) {
			require.NotEmpty(t, tc.txs)
			require.NoError(t, validateInjectedCommit(tc.txs[0], tc.last))
			require.Equal(t, abci.ResponseProcessProposal_ACCEPT, n.processBlock2(t, tc.txs, tc.last))
		})
	}

	// The honest block goes all the way: proposed, accepted, executed, and
	// every validator's attestation is stored.
	txs := n.prepareBlock2(t, honest, maxTxBytes)
	require.Equal(t, [][]byte{honestTx0}, txs, "PrepareProposal injects an honest commit unchanged")
	require.Equal(t, abci.ResponseProcessProposal_ACCEPT, n.processBlock2(t, txs, last))
	n.finalizeBlock2(t, txs, last)

	ctx := n.committedCtx(3)
	bt, found := n.app.XIDKeeper.GetDigestBlockTime(ctx, n.digest)
	require.True(t, found)
	require.Equal(t, vepBlockTime(1).Unix(), bt)
	signed := n.signedAttestations(ctx)
	require.Len(t, signed, len(n.keys))
	for i, key := range n.keys {
		att := signed[vepConsAddr(key)]
		require.Equal(t, hex.EncodeToString(honest.Votes[i].ExtensionSignature), att.Signature)
		require.Equal(t, honest.Votes[i].VoteExtension, att.VoteExtension)
		require.Equal(t, uint64(1), att.Height)
	}
}

// A proposer can hold a last commit in which a faulty validator's extension
// is far over the limit (CometBFT does not run VerifyVoteExtension on every
// vote it keeps). PrepareProposal blanks that extension, so the block stays
// small, is accepted, and records the other validators' attestations.
func TestPrepareProposalBlanksOversizedExtension(t *testing.T) {
	n := vepNewNode(t, vepKeys(3))
	n.commitBlock1(t)

	big := vepPaddedExtension(t, n.digest, 1, vepBlockTime(1).Unix(), 1_000_000)
	local := n.honestCommit(t, 1)
	local.Votes[1] = n.vote(t, n.keys[1], big, 1)

	// The data limit of a block under the test chain's block.max_bytes.
	maxTxBytes := cmttypes.MaxDataBytes(simtestutil.DefaultConsensusParams.Block.MaxBytes, 0, len(n.keys))
	txs := n.prepareBlock2(t, local, maxTxBytes)
	require.NotEmpty(t, txs)
	require.LessOrEqual(t, len(txs[0]), maxInjectedCommitBytes(len(n.keys)))
	require.NoError(t, cmttypes.ToTxs(txs).Validate(maxTxBytes), "CometBFT's check on the PrepareProposal response")

	var injected abci.ExtendedCommitInfo
	require.NoError(t, injected.Unmarshal(txs[0]))
	require.Len(t, injected.Votes, 3)
	require.Equal(t, local.Votes[0], injected.Votes[0])
	require.Equal(t, local.Votes[2], injected.Votes[2])
	require.Equal(t, local.Votes[1].Validator, injected.Votes[1].Validator)
	require.Equal(t, local.Votes[1].BlockIdFlag, injected.Votes[1].BlockIdFlag)
	require.Empty(t, injected.Votes[1].VoteExtension)
	require.Empty(t, injected.Votes[1].ExtensionSignature)
	require.Equal(t, big, local.Votes[1].VoteExtension, "the request is left as it was")

	last := vepLastCommit(local)
	require.Equal(t, abci.ResponseProcessProposal_ACCEPT, n.processBlock2(t, txs, last))
	n.finalizeBlock2(t, txs, last)

	signed := n.signedAttestations(n.committedCtx(3))
	require.Len(t, signed, 2)
	require.Contains(t, signed, vepConsAddr(n.keys[0]))
	require.Contains(t, signed, vepConsAddr(n.keys[2]))
}

// VerifyVoteExtension accepts the extension ExtendVote builds and one padded
// up to the size limit, and rejects one over it, wherever the padding is.
func TestVerifyVoteExtensionRejectsOversizedExtension(t *testing.T) {
	n := vepNewNode(t, vepKeys(1))
	const height = 7
	ctx := n.ctxAt(height)

	verify := func(extension []byte) abci.ResponseVerifyVoteExtension_VerifyStatus {
		res, err := n.app.verifyVoteExtensionHandler()(ctx, &abci.RequestVerifyVoteExtension{Height: height, VoteExtension: extension})
		require.NoError(t, err)
		return res.Status
	}

	resp, err := n.app.extendVoteHandler()(ctx, &abci.RequestExtendVote{
		Height:             height,
		Time:               vepBlockTime(height),
		NextValidatorsHash: bytes.Repeat([]byte{0x77}, 32),
	})
	require.NoError(t, err)
	honest := resp.VoteExtension
	require.NotEmpty(t, honest)
	require.Less(t, len(honest), maxVoteExtensionBytes/2, "an honest extension is far under the limit")
	require.Equal(t, abci.ResponseVerifyVoteExtension_ACCEPT, verify(honest))

	// Padding in a declared field that no handler reads.
	bt := vepBlockTime(height).Unix()
	require.Equal(t, abci.ResponseVerifyVoteExtension_ACCEPT, verify(vepPaddedExtension(t, n.digest, height, bt, maxVoteExtensionBytes)))
	require.Equal(t, abci.ResponseVerifyVoteExtension_REJECT, verify(vepPaddedExtension(t, n.digest, height, bt, maxVoteExtensionBytes+1)))
	require.Equal(t, abci.ResponseVerifyVoteExtension_REJECT, verify(vepPaddedExtension(t, n.digest, height, bt, 1_000_000)))

	// Padding in a field the message does not have (number 15, length
	// delimited), which decoding skips.
	unknown := append([]byte{}, honest...)
	unknown = append(unknown, 0x7a)
	unknown = binary.AppendUvarint(unknown, 2000)
	unknown = append(unknown, make([]byte, 2000)...)
	require.NoError(t, new(xidtypes.AttestationVoteExtension).Unmarshal(unknown))
	require.Equal(t, abci.ResponseVerifyVoteExtension_REJECT, verify(unknown))
}

// ExtendVote returns an empty extension instead of one over the size limit.
func TestExtendVoteNeverReturnsOversizedExtension(t *testing.T) {
	n := vepNewNode(t, vepKeys(1))
	const height = 7
	ctx, _ := n.ctxAt(height).CacheContext()
	req := &abci.RequestExtendVote{Height: height, Time: vepBlockTime(height), NextValidatorsHash: bytes.Repeat([]byte{0x77}, 32)}

	resp, err := n.app.extendVoteHandler()(ctx, req)
	require.NoError(t, err)
	require.NotEmpty(t, resp.VoteExtension)
	require.LessOrEqual(t, len(resp.VoteExtension), maxVoteExtensionBytes)

	n.app.XIDKeeper.SetStateDigest(ctx, xidtypes.StateDigest{Digest: strings.Repeat("d", 2*maxVoteExtensionBytes), Height: height - 1})
	resp, err = n.app.extendVoteHandler()(ctx, req)
	require.NoError(t, err)
	require.Empty(t, resp.VoteExtension)
}

// PreBlocker does not store an attestation for an extension over the size
// limit, even with a good signature from a bonded validator. The same vote
// padded only up to the limit is stored, so the size is what decides.
func TestPreBlockerSkipsOversizedExtension(t *testing.T) {
	n := vepNewNode(t, vepKeys(2))
	ctx := n.ctxAt(7)
	bt := vepBlockTime(6).Unix()
	honest := n.timedVote(t, n.keys[0], 6, bt)

	atLimit := n.vote(t, n.keys[1], vepPaddedExtension(t, n.digest, 6, bt, maxVoteExtensionBytes), 6)
	signed := n.signedAttestations(n.preBlock(t, ctx, vepMarshalCommit(t, honest, atLimit)))
	require.Len(t, signed, 2)
	require.Len(t, signed[vepConsAddr(n.keys[1])].VoteExtension, maxVoteExtensionBytes)

	for _, size := range []int{maxVoteExtensionBytes + 1, 1_000_000} {
		overLimit := n.vote(t, n.keys[1], vepPaddedExtension(t, n.digest, 6, bt, size), 6)
		cctx := n.preBlock(t, ctx, vepMarshalCommit(t, honest, overLimit))
		signed = n.signedAttestations(cctx)
		require.Len(t, signed, 1, "a %d byte extension is not stored", size)
		require.Contains(t, signed, vepConsAddr(n.keys[0]))
		stored, found := n.app.XIDKeeper.GetDigestBlockTime(cctx, n.digest)
		require.True(t, found)
		require.Equal(t, bt, stored)
	}
}

// A panic while tx[0] is processed does not leave PreBlocker, and nothing of
// that block's attestations is written. The panic here is a gas meter running
// out during a store read or write, tried at many gas limits so that it lands
// at every stage, including between two attestation writes.
func TestVoteExtensionPanicLeavesNoPartialWrites(t *testing.T) {
	n := vepNewNode(t, vepKeys(3))
	ctx := n.ctxAt(7)
	txs := [][]byte{vepMarshalCommit(t, n.honestCommit(t, 6).Votes...)}

	// The gas a full run needs.
	full, _ := ctx.CacheContext()
	full = full.WithGasMeter(storetypes.NewInfiniteGasMeter())
	n.app.recordXidVoteExtensions(full, txs)
	total := full.GasMeter().GasConsumed()
	require.Len(t, n.signedAttestations(full), 3)

	withGas := func(limit uint64) sdk.Context {
		cctx, _ := ctx.CacheContext()
		return cctx.WithGasMeter(storetypes.NewGasMeter(limit))
	}

	var midWrite int
	for limit := uint64(0); limit < total; limit += 250 {
		// What the unprotected step leaves behind at this limit.
		bare := withGas(limit)
		require.Panics(t, func() { n.app.recordXidVoteExtensions(bare, txs) }, "gas limit %d", limit)
		if written := len(n.signedAttestations(bare)); written > 0 {
			midWrite++
		}

		guarded := withGas(limit)
		require.NotPanics(t, func() { n.app.processXidVoteExtensions(guarded, txs) }, "gas limit %d", limit)
		require.Equal(t, vepOutcome{}, n.outcome(guarded), "gas limit %d", limit)
	}
	require.Positive(t, midWrite, "some gas limits stop the run after it has written attestations")

	// With enough gas everything is written.
	guarded := withGas(total)
	n.app.processXidVoteExtensions(guarded, txs)
	require.Len(t, n.signedAttestations(guarded), 3)
	_, found := n.app.XIDKeeper.GetDigestBlockTime(guarded.WithGasMeter(storetypes.NewInfiniteGasMeter()), n.digest)
	require.True(t, found)
}

// txsWithinBytes keeps the longest prefix that fits, counting 8 bytes of
// framing per transaction.
func TestTxsWithinBytes(t *testing.T) {
	tx := func(size int) []byte { return make([]byte, size) }
	txs := [][]byte{tx(10), tx(20), tx(5)}

	require.Empty(t, txsWithinBytes(nil, 100))
	require.Empty(t, txsWithinBytes(txs, 0))
	require.Empty(t, txsWithinBytes(txs, -1))
	require.Empty(t, txsWithinBytes(txs, 17), "the first transaction needs 18 bytes")
	require.Equal(t, txs[:1], txsWithinBytes(txs, 18))
	require.Equal(t, txs[:1], txsWithinBytes(txs, 45), "the second transaction needs 28 more")
	require.Equal(t, txs[:2], txsWithinBytes(txs, 46))
	require.Equal(t, txs[:2], txsWithinBytes(txs, 58))
	require.Equal(t, txs, txsWithinBytes(txs, 59))
	require.Equal(t, txs, txsWithinBytes(txs, 1_000_000))

	// It is a prefix: a transaction that does not fit ends the selection,
	// even when a later one would fit.
	require.Empty(t, txsWithinBytes([][]byte{tx(100), tx(1)}, 50))
}

// boundedExtendedCommit blanks the extension and signature of a vote when
// either is over its limit, keeps everything else, and leaves its argument
// alone.
func TestBoundedExtendedCommit(t *testing.T) {
	addr := func(b byte) []byte { return bytes.Repeat([]byte{b}, 20) }
	in := abci.ExtendedCommitInfo{Round: 3, Votes: []abci.ExtendedVoteInfo{
		{Validator: abci.Validator{Address: addr(1), Power: 10}, VoteExtension: []byte("ext"), ExtensionSignature: make([]byte, 64), BlockIdFlag: cmtproto.BlockIDFlagCommit},
		{Validator: abci.Validator{Address: addr(2), Power: 20}, VoteExtension: make([]byte, maxVoteExtensionBytes+1), ExtensionSignature: make([]byte, 64), BlockIdFlag: cmtproto.BlockIDFlagCommit},
		{Validator: abci.Validator{Address: addr(3), Power: 30}, VoteExtension: []byte("ext"), ExtensionSignature: make([]byte, maxExtensionSignatureBytes+1), BlockIdFlag: cmtproto.BlockIDFlagCommit},
		{Validator: abci.Validator{Address: addr(4), Power: 40}, VoteExtension: make([]byte, maxVoteExtensionBytes), ExtensionSignature: make([]byte, maxExtensionSignatureBytes), BlockIdFlag: cmtproto.BlockIDFlagCommit},
		{Validator: abci.Validator{Address: addr(5), Power: 50}, BlockIdFlag: cmtproto.BlockIDFlagAbsent},
	}}
	before, err := in.Marshal()
	require.NoError(t, err)

	out := boundedExtendedCommit(in)

	after, err := in.Marshal()
	require.NoError(t, err)
	require.Equal(t, before, after, "the argument is not modified")
	require.Len(t, in.Votes[1].VoteExtension, maxVoteExtensionBytes+1)
	require.Len(t, in.Votes[2].ExtensionSignature, maxExtensionSignatureBytes+1)

	require.Equal(t, in.Round, out.Round)
	require.Len(t, out.Votes, len(in.Votes))
	for i := range in.Votes {
		require.Equal(t, in.Votes[i].Validator, out.Votes[i].Validator, "vote %d", i)
		require.Equal(t, in.Votes[i].BlockIdFlag, out.Votes[i].BlockIdFlag, "vote %d", i)
	}
	for _, i := range []int{0, 3, 4} {
		require.Equal(t, in.Votes[i], out.Votes[i], "vote %d is within the limits and kept", i)
	}
	for _, i := range []int{1, 2} {
		require.Empty(t, out.Votes[i].VoteExtension, "vote %d", i)
		require.Empty(t, out.Votes[i].ExtensionSignature, "vote %d", i)
	}

	require.Empty(t, boundedExtendedCommit(abci.ExtendedCommitInfo{}).Votes)

	// What comes out always passes the check ProcessProposal runs.
	bz, err := out.Marshal()
	require.NoError(t, err)
	require.NoError(t, validateInjectedCommit(bz, vepLastCommit(in)))
}

// The size bound on tx[0] leaves room for the largest commit an honest
// proposer can inject: every extension and signature at its limit, the
// largest voting power and the largest round.
func TestMaxInjectedCommitBytesCoversLargestHonestCommit(t *testing.T) {
	for _, votes := range []int{1, 4, 21, 150, 500} {
		ec := abci.ExtendedCommitInfo{Round: math.MaxInt32}
		for i := 0; i < votes; i++ {
			addr := make([]byte, 20)
			binary.BigEndian.PutUint32(addr, uint32(i)+1)
			ec.Votes = append(ec.Votes, abci.ExtendedVoteInfo{
				Validator:          abci.Validator{Address: addr, Power: math.MaxInt64},
				VoteExtension:      bytes.Repeat([]byte{0xff}, maxVoteExtensionBytes),
				ExtensionSignature: bytes.Repeat([]byte{0xff}, maxExtensionSignatureBytes),
				BlockIdFlag:        cmtproto.BlockIDFlagCommit,
			})
		}
		bz, err := ec.Marshal()
		require.NoError(t, err)
		require.LessOrEqual(t, len(bz), maxInjectedCommitBytes(votes), "%d votes", votes)
		require.NoError(t, validateInjectedCommit(bz, vepLastCommit(ec)), "%d votes", votes)
	}
}

// Without an app-side mempool CometBFT picks the transactions and fills the
// block's data limit with them. PrepareProposal then has to drop from the end
// what the injected commit pushes out, or CometBFT refuses to propose the
// block.
func TestPrepareProposalWithoutAppMempoolStaysWithinMaxTxBytes(t *testing.T) {
	n := vepNewNode(t, vepKeys(3))
	n.app.evmPrepareProposal = nil
	ctx := n.ctxAt(7)
	local := n.honestCommit(t, 6)

	var txs [][]byte
	for i := 0; i < 20; i++ {
		txs = append(txs, bytes.Repeat([]byte{byte(i)}, 500))
	}
	// CometBFT filled the block exactly.
	maxTxBytes := cmttypes.ComputeProtoSizeForTxs(cmttypes.ToTxs(txs))

	resp, err := n.app.prepareProposalWithVoteExts()(ctx, &abci.RequestPrepareProposal{
		Height: 7, MaxTxBytes: maxTxBytes, LocalLastCommit: local, Txs: txs,
	})
	require.NoError(t, err)
	require.Equal(t, vepMarshalCommit(t, local.Votes...), resp.Txs[0])
	require.NoError(t, cmttypes.ToTxs(resp.Txs).Validate(maxTxBytes), "CometBFT's check on the PrepareProposal response")
	kept := resp.Txs[1:]
	require.NotEmpty(t, kept)
	require.Less(t, len(kept), len(txs))
	require.Equal(t, txs[:len(kept)], kept, "transactions are dropped from the end only")

	// With room to spare nothing is dropped.
	resp, err = n.app.prepareProposalWithVoteExts()(ctx, &abci.RequestPrepareProposal{
		Height: 7, MaxTxBytes: 10 * maxTxBytes, LocalLastCommit: local, Txs: txs,
	})
	require.NoError(t, err)
	require.Equal(t, txs, resp.Txs[1:])
}
