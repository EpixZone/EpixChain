package mempool

import (
	"math/big"
	"time"

	abci "github.com/cometbft/cometbft/abci/types"
	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"github.com/cosmos/evm/testutil/integration"
	"github.com/cosmos/evm/testutil/integration/evm/network"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// TestProposalWithSkippedEVMTxIsAccepted checks that the block an honest
// proposer builds is never rejected by ProcessProposal.
//
// One account has three pending EVM transactions with nonces 0, 1 and 2. The
// middle one passes the ante handler in PrepareProposal but does not fit the
// block (too many bytes, or too much gas), so it is left out, and the
// proposer can still select nonce 2 after it. A ProcessProposal that ran the
// ante handler on every transaction would see a nonce gap there and reject
// the whole block on every validator, which stalls the chain. Whatever
// PrepareProposal returns, ProcessProposal must accept it.
func (s *IntegrationTestSuite) TestProposalWithSkippedEVMTxIsAccepted() {
	for _, mode := range []string{"bytes", "gas"} {
		s.Run(mode, func() {
			s.TearDownTest()
			saved := s.options
			if mode == "gas" {
				cp := *integration.DefaultConsensusParams
				cp.Block = &tmproto.BlockParams{MaxBytes: 22020096, MaxGas: 30_000_000}
				s.options = []network.ConfigOption{network.WithConsensusParams(&cp)}
			}
			s.SetupTest()
			s.options = saved

			key := s.keyring.GetKey(0)
			to := s.keyring.GetKey(1).Addr
			signed := func(nonce uint64, data []byte, gas uint64) sdk.Tx {
				tx, err := s.factory.GenerateSignedEthTx(key.Priv, evmtypes.EvmTxArgs{
					Nonce:    nonce,
					To:       &to,
					Amount:   big.NewInt(1000),
					GasLimit: gas,
					GasPrice: big.NewInt(2000000000),
					Input:    data,
				})
				s.Require().NoError(err)
				return tx
			}

			var txs []sdk.Tx
			maxTxBytes := int64(1_000_000)
			if mode == "bytes" {
				// The middle transaction alone is larger than the block.
				txs = []sdk.Tx{signed(0, nil, 21000), signed(1, make([]byte, 3000), 200000), signed(2, nil, 21000)}
				maxTxBytes = 1000
			} else {
				// The first two together need more gas than the block has.
				txs = []sdk.Tx{signed(0, nil, 16_000_000), signed(1, nil, 16_000_000), signed(2, nil, 21000)}
			}
			for _, tx := range txs {
				s.Require().NoError(s.insertTx(tx))
			}
			time.Sleep(500 * time.Millisecond)

			ctx := s.network.GetContext()
			height := ctx.BlockHeight() + 1
			blockTime := ctx.BlockTime().Add(time.Second)
			prep, err := s.network.App.PrepareProposal(&abci.RequestPrepareProposal{
				MaxTxBytes: maxTxBytes,
				Height:     height,
				Time:       blockTime,
			})
			s.Require().NoError(err)
			s.Require().NotEmpty(prep.Txs, "the proposer selects at least the first transaction")
			s.Require().Less(len(prep.Txs), len(txs), "the transaction that does not fit is left out")

			proc, err := s.network.App.ProcessProposal(&abci.RequestProcessProposal{
				Txs:    prep.Txs,
				Height: height,
				Time:   blockTime,
			})
			s.Require().NoError(err)
			s.Require().Equal(abci.ResponseProcessProposal_ACCEPT, proc.Status,
				"ProcessProposal must accept the block PrepareProposal built (%d of %d transactions selected)", len(prep.Txs), len(txs))
		})
	}
}
