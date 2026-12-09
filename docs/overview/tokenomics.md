# EpixChain Tokenomics

EpixChain features a carefully designed tokenomics model that balances fair distribution, sustainable growth, and long-term value creation. Our custom EpixMint module implements dynamic token emission: the emission rate falls by 25% per year for 20 years and then stays at a small constant tail rate until the maximum supply of 42 billion EPIX is reached. About 36.75 billion EPIX exists after 20 years, and the cap is reached around year 177.

## Token Overview

### EPIX Token Specifications

| Property | Value |
|----------|-------|
| **Symbol** | EPIX |
| **Name** | EpixChain |
| **Decimals** | 18 |
| **Base Denomination** | aepix (1 EPIX = 10^18 aepix) |
| **Maximum Supply** | 42,000,000,000 EPIX (42 billion) |
| **Genesis Supply** | 23,689,538 EPIX |
| **Initial Annual Emission Rate** | 10.527 billion EPIX per year at genesis (about 9.21 billion EPIX minted in year 1) |
| **Emission Reduction** | 25% annually |

## Fair Launch Model

### No Investors, No Team Funds

EpixChain launched with a commitment to true decentralization:

- **0% Investor Allocation**: No venture capital or private investor tokens
- **0% Team Allocation**: No pre-allocated tokens for the development team
- **100% Community**: All tokens distributed to the community through fair mechanisms

### Genesis Distribution

**Total Genesis Supply: 23,689,538 EPIX**

1. **Airdrop to Snapshot Holders**: 11,844,769 EPIX (50%)
   - Distributed to holders captured in the snapshot
   - Fair distribution based on historical participation

2. **Community Pool**: 11,844,769 EPIX (50%)
   - Controlled by governance for ecosystem development
   - Funding for grants, partnerships, and community initiatives

## Dynamic Emission Schedule

### EpixMint Module

Our custom minting module implements sophisticated tokenomics:

```mermaid
graph LR
    A[Block Production] --> B[Calculate Emission]
    B --> C[Apply 25% Annual Reduction]
    C --> D[Check Max Supply]
    D --> E[Mint Tokens]
    E --> F[Distribute Rewards]
    F --> G[Update State]
```

### Annual Emission Breakdown

| Year | Rate at start of year (EPIX/year) | Minted in the year (EPIX) | Cumulative supply (EPIX) |
|------|----------------------------------|--------------------------|-------------------------|
| 0 (Genesis) | - | - | 23,689,538 |
| 1 | 10,527,000,000 | 9,211,124,750 | 9,234,814,288 |
| 2 | 7,895,250,000 | 6,908,343,562 | 16,143,157,850 |
| 3 | 5,921,437,500 | 5,181,257,672 | 21,324,415,522 |
| 4 | 4,441,078,125 | 3,885,943,254 | 25,210,358,775 |
| 5 | 3,330,808,594 | 2,914,457,440 | 28,124,816,216 |
| 10 | 790,416,492 | 691,614,412 | 34,793,345,300 |
| 15 | 187,569,539 | 164,123,342 | 36,375,818,511 |
| 20 | 44,511,131 | 38,947,238 | 36,751,346,821 |
| 21 and later | 33,383,348 | 33,383,348 | 42,000,000,000 around year 177 |

The emission rate is reduced a little every block, not once a year, so the rate is already below 10.527 billion EPIX per year after the first block and each year mints 87.5% of the rate it starts with. From year 20 on the rate stays at about 33.4 million EPIX per year. Years are schedule years: 31,536,000 / `block_time_seconds` blocks each (5,256,000 blocks at 6 seconds).

### Key Features

**Emission per Block**
- A fixed amount is minted per block: the current annual rate divided by the blocks per year that the `block_time_seconds` parameter gives
- The chain does not measure real block times. If blocks are made faster or slower than `block_time_seconds` says, more or less is minted per real year by the same ratio
- When governance changes `block_time_seconds`, the amount per block changes so the annual rate stays the same, and the chain stays at the same point of the schedule

**Maximum Supply Protection**
- Nothing is minted while the total supply is at or above 42 billion EPIX
- The last mint before the cap is cut down to the room that is left
- The cap is on the supply that exists. Coins that are burned, such as xID registration fees, make room under the cap and are minted again later through the tail emission

**Smooth Decay**
- 25% annual reduction in emission rate for 20 years, applied every block
- Constant tail emission of about 33.4 million EPIX per year after that
- Predictable long-term supply schedule
- Balances early adoption incentives with long-term sustainability

## Token Distribution Mechanisms

### Staking Rewards

**Validator Rewards**
- Block production rewards from newly minted tokens
- Commission from delegator rewards
- Slashing penalties for misbehavior

**Delegator Rewards**
- Proportional share of validator rewards
- Compound through automatic re-delegation
- Liquid staking compatibility

### Community Pool

**Funding Sources**
- 2% community tax on staking rewards (configurable)
- Genesis allocation of 11.8M EPIX
- Governance-directed allocations

**Usage**
- Developer grants and bounties
- Marketing and ecosystem development
- Infrastructure and tooling support
- Community events and initiatives

## Governance Economics

### Voting Power

- **1 EPIX = 1 Vote** (when staked)
- Delegated tokens inherit voting power
- Validators can vote on behalf of delegators
- Delegators can override validator votes

### Proposal Economics

| Parameter | Value |
|-----------|-------|
| **Minimum Deposit** | 1,000 EPIX |
| **Voting Period** | 7 days |
| **Quorum** | 33.4% of staked tokens |
| **Pass Threshold** | 50% of participating votes |
| **Veto Threshold** | 33.4% of participating votes |

### Governance Parameters

**Modifiable via Governance**
- Block time (currently 6 seconds)
- Community tax rate (currently 2%)
- Staking parameters
- Slashing conditions
- IBC parameters

## Economic Incentives

### Staking Economics

**Annual Percentage Rate (APR)**
- Variable based on total staked percentage
- Target: 60-70% of total supply staked
- Higher rewards when less tokens are staked
- Lower rewards when more tokens are staked

**Slashing Conditions**
- **Double Sign**: 5% of staked tokens slashed
- **Downtime**: 1% of staked tokens slashed
- **Tombstoning**: Permanent exclusion for severe violations

### Transaction Economics

**Gas Fees**
- Paid in EPIX tokens
- Dynamic pricing based on network congestion
- Burned or redistributed to validators
- Optimized for low-cost transactions

**Cross-Chain Fees**
- IBC transfer fees in EPIX
- Relayer incentivization
- Cross-chain security deposits

## Utility and Use Cases

### Network Utility

1. **Transaction Fees**: Pay for all network operations
2. **Staking**: Secure the network and earn rewards
3. **Governance**: Vote on protocol upgrades and parameters
4. **IBC Transfers**: Cross-chain asset movement
5. **Smart Contract Gas**: Execute EVM transactions

### EpixNet Integration

1. **Hosting Fees**: Pay for decentralized web hosting
2. **Content Delivery**: Incentivize content distribution
3. **Storage Payments**: Decentralized storage services
4. **Bandwidth Rewards**: Compensate network participants

### DeFi Integration

1. **Liquidity Provision**: DEX and AMM participation
2. **Lending/Borrowing**: Collateral for DeFi protocols
3. **Yield Farming**: Earn additional rewards
4. **Cross-Chain DeFi**: Participate in multi-chain protocols

## Long-Term Sustainability

### Deflationary Mechanisms

- **Transaction Fee Burning**: Reduce circulating supply
- **Slashing**: Remove tokens from circulation
- **Lost Keys**: Natural supply reduction over time

### Value Accrual

- **Network Growth**: Increased demand for EPIX
- **EpixNet Adoption**: Utility-driven demand
- **Cross-Chain Activity**: IBC ecosystem growth
- **DeFi Integration**: Expanded use cases

### Economic Security

- **High Staking Ratio**: Strong network security
- **Validator Diversity**: Decentralized consensus
- **Governance Participation**: Community-driven decisions
- **Transparent Tokenomics**: Predictable supply schedule

---

*EpixChain's tokenomics are designed to create a sustainable, fair, and valuable ecosystem that grows with adoption while maintaining strong economic incentives for all participants.*
