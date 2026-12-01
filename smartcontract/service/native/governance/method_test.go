/*
 * Copyright (C) 2018 The ontology Authors
 * This file is part of The ontology library.
 *
 * The ontology is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Lesser General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * The ontology is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU Lesser General Public License for more details.
 *
 * You should have received a copy of the GNU Lesser General Public License
 * along with the ontology.  If not, see <http://www.gnu.org/licenses/>.
 */

package governance

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"testing"

	"github.com/ontio/ontology-crypto/keypair"
	"github.com/ontio/ontology/account"
	"github.com/ontio/ontology/common"
	"github.com/ontio/ontology/common/config"
	"github.com/ontio/ontology/common/constants"
	cstates "github.com/ontio/ontology/core/states"
	"github.com/ontio/ontology/core/store/leveldbstore"
	"github.com/ontio/ontology/core/store/overlaydb"
	"github.com/ontio/ontology/core/types"
	smartcontractcontext "github.com/ontio/ontology/smartcontract/context"
	"github.com/ontio/ontology/smartcontract/event"
	"github.com/ontio/ontology/smartcontract/service/native"
	"github.com/ontio/ontology/smartcontract/service/native/global_params"
	nativeont "github.com/ontio/ontology/smartcontract/service/native/ont"
	"github.com/ontio/ontology/smartcontract/service/native/utils"
	"github.com/ontio/ontology/smartcontract/states"
	"github.com/ontio/ontology/smartcontract/storage"
)

func TestAuthorizeInfoIteratorIsolatesPrefixedPeerRewards(t *testing.T) {
	harness := newGovernanceTestHarness(t)

	peerAccount := account.NewAccount("")
	peerPubkey := hex.EncodeToString(keypair.SerializePublicKey(peerAccount.PublicKey))
	suffixedPeerPubkey := peerPubkey + "00"
	normalPeerAccount := account.NewAccount("")
	normalPeerPubkey := hex.EncodeToString(keypair.SerializePublicKey(normalPeerAccount.PublicKey))

	peerOwner := common.Address{1}
	aliasOwner := common.Address{2}
	peerDelegator := common.Address{3}
	aliasDelegator := common.Address{4}
	normalPeerOwner := common.Address{5}
	normalPeerDelegator := common.Address{6}

	harness.RegisterCandidate(peerPubkey, peerOwner, 100)
	harness.RegisterCandidate(normalPeerPubkey, normalPeerOwner, 100)
	// Current crypto rejects suffixed public keys, so seed the alias as a
	// historical on-chain Peer. All user operations below use public methods.
	harness.SeedHistoricalPeer(suffixedPeerPubkey, aliasOwner, 100, 4)

	harness.ChangeMaxAuthorization(peerPubkey, peerOwner, 1000)
	harness.ChangeMaxAuthorization(suffixedPeerPubkey, aliasOwner, 1000)
	harness.ChangeMaxAuthorization(normalPeerPubkey, normalPeerOwner, 1000)

	harness.SetFeePercentage(peerPubkey, peerOwner, 0, 0)
	harness.SetFeePercentage(suffixedPeerPubkey, aliasOwner, 0, 0)
	harness.SetFeePercentage(normalPeerPubkey, normalPeerOwner, 0, 0)

	harness.AuthorizeForPeer(peerDelegator, []string{peerPubkey}, []uint32{100})
	harness.AuthorizeForPeer(aliasDelegator, []string{suffixedPeerPubkey}, []uint32{100})
	harness.AuthorizeForPeer(normalPeerDelegator, []string{normalPeerPubkey}, []uint32{100})

	// Commit 1 activates NewPos, commit 2 advances the T+2 fee window, and
	// commit 3 executes candidate fee splitting with the configured fee active.
	harness.CommitDposRounds(3)

	peerDelegatorFee := harness.SplitFee(peerDelegator)
	aliasDelegatorFee := harness.SplitFee(aliasDelegator)
	normalDelegatorFee := harness.SplitFee(normalPeerDelegator)

	if peerDelegatorFee != normalDelegatorFee {
		t.Fatalf("canonical delegator received %d, normal delegator received %d", peerDelegatorFee, normalDelegatorFee)
	}
	if aliasDelegatorFee != normalDelegatorFee {
		t.Fatalf("suffixed delegator received %d, normal delegator received %d",
			aliasDelegatorFee, normalDelegatorFee)
	}

	canonicalInfo := harness.AuthorizeInfo(peerPubkey, peerDelegator)
	if canonicalInfo.PeerPubkey != peerPubkey {
		t.Fatalf("canonical record moved to %s", canonicalInfo.PeerPubkey)
	}
	aliasInfo := harness.AuthorizeInfo(suffixedPeerPubkey, aliasDelegator)
	if aliasInfo.PeerPubkey != suffixedPeerPubkey {
		t.Fatalf("suffixed record moved to %s", aliasInfo.PeerPubkey)
	}
}

func TestAuthorizeInfoIteratorValidatesKeyAddress(t *testing.T) {
	store := leveldbstore.NewMemLevelDBStore()
	cache := storage.NewCacheDB(overlaydb.NewOverlayDB(store))
	service := &native.NativeService{CacheDB: cache}
	contract := utils.GovernanceContractAddress

	peerPubkey := []byte{1, 2, 3}
	keyAddress := common.Address{1}
	valueAddress := common.Address{2}
	info := &AuthorizeInfo{
		PeerPubkey:   hex.EncodeToString(peerPubkey),
		Address:      valueAddress,
		CandidatePos: 1,
	}
	cache.Put(
		utils.ConcatKey(contract, AUTHORIZE_INFO_POOL, peerPubkey, keyAddress[:]),
		cstates.GenRawStorageItem(common.SerializeToBytes(info)),
	)

	iter := newAuthorizeInfoIterator(service, contract, peerPubkey)
	defer iter.Release()
	if iter.First() {
		t.Fatal("mismatched key address was accepted")
	}
	if iter.Error() == nil {
		t.Fatal("expected key address validation error")
	}
}

func TestSortPeerPoolItemsForVmDeterministic(t *testing.T) {
	peerAddress := common.Address{9}
	lowerOwner := common.Address{1}
	higherOwner := common.Address{2}
	items := []*PeerPoolItemForVm{
		{Index: 1, PeerAddress: peerAddress, Address: higherOwner},
		{Index: 2, PeerAddress: peerAddress, Address: lowerOwner},
		{Index: 2, PeerAddress: peerAddress, Address: higherOwner},
	}

	sortPeerPoolItemsForVm(items)

	if items[0].Index != 2 || items[0].Address != higherOwner ||
		items[1].Index != 2 || items[1].Address != lowerOwner ||
		items[2].Index != 1 {
		t.Fatalf("unexpected peer pool order: %+v", items)
	}
}

func TestBlacklistedAndQuitPeerWithdrawalAccounting(t *testing.T) {
	harness := newGovernanceTestHarness(t)

	peerAccount := account.NewAccount("")
	peerPubkey := hex.EncodeToString(keypair.SerializePublicKey(peerAccount.PublicKey))
	suffixedPeerPubkey := peerPubkey + "00"
	normalPeerAccount := account.NewAccount("")
	normalPeerPubkey := hex.EncodeToString(keypair.SerializePublicKey(normalPeerAccount.PublicKey))

	peerOwner := common.Address{11}
	aliasOwner := common.Address{12}
	normalPeerOwner := common.Address{13}
	peerDelegator := common.Address{14}
	aliasDelegator := common.Address{15}
	normalPeerDelegator := common.Address{16}
	treasury := common.Address{17}

	harness.RegisterCandidate(peerPubkey, peerOwner, 100)
	harness.SeedHistoricalPeer(suffixedPeerPubkey, aliasOwner, 100, 4)
	harness.RegisterCandidate(normalPeerPubkey, normalPeerOwner, 100)

	for peer, owner := range map[string]common.Address{
		peerPubkey:         peerOwner,
		suffixedPeerPubkey: aliasOwner,
		normalPeerPubkey:   normalPeerOwner,
	} {
		harness.ChangeMaxAuthorization(peer, owner, 1000)
		harness.SetFeePercentage(peer, owner, 0, 0)
	}

	harness.AuthorizeForPeer(peerDelegator, []string{peerPubkey}, []uint32{100})
	harness.AuthorizeForPeer(aliasDelegator, []string{suffixedPeerPubkey}, []uint32{100})
	harness.AuthorizeForPeer(normalPeerDelegator, []string{normalPeerPubkey}, []uint32{100})

	// Activate CandidatePos and the configured fee window before exiting.
	harness.CommitDposRounds(3)
	harness.AdvanceTime(constants.UNBOUND_TIME_INTERVAL)

	harness.BlackNode([]string{peerPubkey, suffixedPeerPubkey})
	harness.QuitNode(normalPeerPubkey, normalPeerOwner)
	harness.AdvanceHeight()
	harness.CommitDpos()

	for _, peer := range []string{peerPubkey, suffixedPeerPubkey, normalPeerPubkey} {
		if harness.HasPeer(peer) {
			t.Fatalf("peer %s was not removed", peer)
		}
	}

	peerInfo := harness.AuthorizeInfo(peerPubkey, peerDelegator)
	aliasInfo := harness.AuthorizeInfo(suffixedPeerPubkey, aliasDelegator)
	normalInfo := harness.AuthorizeInfo(normalPeerPubkey, normalPeerDelegator)
	normalOwnerInfo := harness.AuthorizeInfo(normalPeerPubkey, normalPeerOwner)
	peerOwnerInfo := harness.AuthorizeInfo(peerPubkey, peerOwner)

	if peerInfo.WithdrawUnfreezePos != 95 || aliasInfo.WithdrawUnfreezePos != 95 {
		t.Fatalf("blacklisted delegators withdrawable ONT: peer=%d alias=%d",
			peerInfo.WithdrawUnfreezePos, aliasInfo.WithdrawUnfreezePos)
	}
	if normalInfo.WithdrawUnfreezePos != 100 || normalOwnerInfo.WithdrawUnfreezePos != 100 {
		t.Fatalf("normal exit withdrawable ONT: delegator=%d owner=%d",
			normalInfo.WithdrawUnfreezePos, normalOwnerInfo.WithdrawUnfreezePos)
	}
	if peerOwnerInfo.WithdrawUnfreezePos != 0 {
		t.Fatalf("blacklisted owner unexpectedly has %d withdrawable ONT", peerOwnerInfo.WithdrawUnfreezePos)
	}

	for _, peer := range []string{peerPubkey, suffixedPeerPubkey} {
		penalty := harness.PenaltyStake(peer)
		if penalty.InitPos != 100 || penalty.AuthorizePos != 5 {
			t.Fatalf("penalty stake for %s: init=%d authorize=%d", peer, penalty.InitPos, penalty.AuthorizePos)
		}
	}
	if harness.PenaltyStake(normalPeerPubkey).InitPos != 0 {
		t.Fatal("normally exited peer has penalty stake")
	}

	if harness.TotalStake(peerOwner).Stake != 0 || harness.TotalStake(aliasOwner).Stake != 0 {
		t.Fatal("blacklisted owners retain total stake")
	}
	if harness.TotalStake(peerDelegator).Stake != 95 || harness.TotalStake(aliasDelegator).Stake != 95 {
		t.Fatal("blacklisted delegators have unexpected total stake")
	}
	if harness.TotalStake(normalPeerOwner).Stake != 100 || harness.TotalStake(normalPeerDelegator).Stake != 100 {
		t.Fatal("normally exited participants have unexpected total stake")
	}

	governance := harness.contract
	for _, account := range []common.Address{
		peerOwner, aliasOwner, peerDelegator, aliasDelegator,
	} {
		if harness.tokens.sum("ONG", "transferFrom", utils.OntContractAddress, account) == 0 {
			t.Fatalf("missing ONG settlement for %s", account.ToBase58())
		}
	}

	harness.Withdraw(peerDelegator, []string{peerPubkey}, []uint32{95})
	harness.Withdraw(aliasDelegator, []string{suffixedPeerPubkey}, []uint32{95})
	harness.Withdraw(normalPeerDelegator, []string{normalPeerPubkey}, []uint32{100})
	harness.Withdraw(normalPeerOwner, []string{normalPeerPubkey}, []uint32{100})

	if harness.tokens.sum("ONT", "transfer", governance, peerDelegator) != 95 ||
		harness.tokens.sum("ONT", "transfer", governance, aliasDelegator) != 95 {
		t.Fatal("blacklisted delegators withdrew unexpected ONT")
	}
	if harness.tokens.sum("ONT", "transfer", governance, normalPeerDelegator) != 100 ||
		harness.tokens.sum("ONT", "transfer", governance, normalPeerOwner) != 100 {
		t.Fatal("normally exited participants withdrew unexpected ONT")
	}

	harness.AdvanceTime(constants.UNBOUND_TIME_INTERVAL)
	harness.TransferPenalty(peerPubkey, treasury)
	harness.TransferPenalty(suffixedPeerPubkey, treasury)
	if harness.tokens.sum("ONT", "transfer", governance, treasury) != 210 {
		t.Fatal("penalty ONT transfer amount mismatch")
	}
	if harness.tokens.sum("ONG", "transferFrom", utils.OntContractAddress, treasury) == 0 {
		t.Fatal("penalty ONG settlement is zero")
	}
}

type governanceTestHarness struct {
	native   *native.NativeService
	contract common.Address
	operator common.Address
	tokens   *tokenTransferTracker
	t        *testing.T
}

type tokenTransfer struct {
	Asset  string
	Method string
	From   common.Address
	To     common.Address
	Amount uint64
}

type tokenTransferTracker struct {
	transfers []tokenTransfer
}

func (this *tokenTransferTracker) record(asset, method string, input []byte) error {
	switch method {
	case "transfer":
		states := new(nativeont.TransferStates)
		if err := states.Deserialization(common.NewZeroCopySource(input)); err != nil {
			return err
		}
		for _, state := range states.States {
			this.transfers = append(this.transfers, tokenTransfer{
				Asset: asset, Method: method, From: state.From, To: state.To, Amount: state.Value,
			})
		}
	case "transferFrom":
		state := new(nativeont.TransferFrom)
		if err := state.Deserialization(common.NewZeroCopySource(input)); err != nil {
			return err
		}
		this.transfers = append(this.transfers, tokenTransfer{
			Asset: asset, Method: method,
			From: state.TransferState.From, To: state.TransferState.To, Amount: state.TransferState.Value,
		})
	}
	return nil
}

func (this *tokenTransferTracker) sum(asset, method string, from, to common.Address) uint64 {
	var total uint64
	for _, transfer := range this.transfers {
		if transfer.Asset == asset && transfer.Method == method &&
			transfer.From == from && transfer.To == to {
			total += transfer.Amount
		}
	}
	return total
}

func (h *governanceTestHarness) SeedHistoricalPeer(
	peerPubkey string,
	owner common.Address,
	initPos uint64,
	index uint32,
) {
	h.t.Helper()

	view, err := GetView(h.native, h.contract)
	if err != nil {
		h.t.Fatal(err)
	}
	peerPool, err := GetPeerPoolMap(h.native, h.contract, view)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, exists := peerPool.PeerPoolMap[peerPubkey]; exists {
		h.t.Fatalf("peer %s already exists", peerPubkey)
	}
	peerPool.PeerPoolMap[peerPubkey] = &PeerPoolItem{
		Index:      index,
		PeerPubkey: peerPubkey,
		Address:    owner,
		Status:     CandidateStatus,
		InitPos:    initPos,
	}
	if err := putPeerPoolMap(h.native, h.contract, view, peerPool); err != nil {
		h.t.Fatal(err)
	}
	if err := putPromisePos(h.native, h.contract, &PromisePos{
		PeerPubkey: peerPubkey,
		PromisePos: initPos,
	}); err != nil {
		h.t.Fatal(err)
	}
	if err := depositTotalStake(h.native, h.contract, owner, initPos); err != nil {
		h.t.Fatal(err)
	}
}

func newGovernanceTestHarness(t *testing.T) *governanceTestHarness {
	t.Helper()

	height := config.GetSelfGovRegisterHeight()
	if newPeerCostHeight := config.GetNewPeerCostHeight(); height <= newPeerCostHeight {
		height = newPeerCostHeight + 1
	}
	if height == 0 {
		height = 1
	}

	store := leveldbstore.NewMemLevelDBStore()
	cache := storage.NewCacheDB(overlaydb.NewOverlayDB(store))
	tx := &types.Transaction{
		TxType: types.InvokeNeo,
	}
	service := &native.NativeService{
		CacheDB:    cache,
		ServiceMap: make(map[string]native.Handler),
		Tx:         tx,
		Height:     height,
		Time:       constants.GENESIS_BLOCK_TIMESTAMP + 3600,
		ContextRef: newTestContextRef(tx),
	}
	tokenTracker := new(tokenTransferTracker)

	installNativeContract(t, utils.GovernanceContractAddress, RegisterGovernanceContract)
	installNativeTestHandler(t, utils.OntContractAddress, "ONT", tokenTracker, "transfer", "transferFrom")
	installNativeTestHandler(t, utils.OngContractAddress, "ONG", tokenTracker, "transfer", "transferFrom", "balanceOf")

	operator := common.Address{7}
	role := common.NewZeroCopySink(nil)
	utils.EncodeAddress(role, operator)
	cache.Put(
		global_params.GenerateOperatorKey(utils.ParamContractAddress),
		cstates.GenRawStorageItem(role.Bytes()),
	)

	if err := putGlobalParam(service, utils.GovernanceContractAddress, &GlobalParam{
		CandidateFee: 0,
		MinInitStake: 1,
		CandidateNum: 10,
		PosLimit:     20,
		A:            50,
		B:            50,
		Yita:         5,
		Penalty:      5,
	}); err != nil {
		t.Fatal(err)
	}
	if err := putGlobalParam2(service, utils.GovernanceContractAddress, &GlobalParam2{
		MinAuthorizePos:      1,
		CandidateFeeSplitNum: 10,
	}); err != nil {
		t.Fatal(err)
	}
	if err := putGovernanceView(service, utils.GovernanceContractAddress, &GovernanceView{
		View:   7,
		Height: height - 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := putConfig(service, utils.GovernanceContractAddress, &Configuration{
		N:                    1,
		C:                    1,
		K:                    1,
		L:                    16,
		BlockMsgDelay:        5000,
		HashMsgDelay:         5000,
		PeerHandshakeTimeout: 10,
		MaxBlockChangeView:   1,
	}); err != nil {
		t.Fatal(err)
	}
	curve := make([]uint32, 101)
	for i := range curve {
		curve[i] = 1
	}
	if err := putSplitCurve(service, utils.GovernanceContractAddress, &SplitCurve{
		Yi: curve,
	}); err != nil {
		t.Fatal(err)
	}
	if err := putCandidateIndex(service, utils.GovernanceContractAddress, 2); err != nil {
		t.Fatal(err)
	}
	dummyPeerAccount := account.NewAccount("")
	dummyPeerPubkey := hex.EncodeToString(keypair.SerializePublicKey(dummyPeerAccount.PublicKey))
	for _, view := range []uint32{6, 7} {
		if err := putPeerPoolMap(service, utils.GovernanceContractAddress, view, &PeerPoolMap{
			PeerPoolMap: map[string]*PeerPoolItem{
				dummyPeerPubkey: {
					Index:      1,
					PeerPubkey: dummyPeerPubkey,
					Address:    common.Address{9},
					Status:     ConsensusStatus,
					InitPos:    1000,
				},
			},
		}); err != nil {
			t.Fatal(err)
		}
	}

	return &governanceTestHarness{
		native:   service,
		contract: utils.GovernanceContractAddress,
		operator: operator,
		tokens:   tokenTracker,
		t:        t,
	}
}

func (h *governanceTestHarness) invoke(method string, input []byte, signers ...common.Address) {
	h.t.Helper()

	h.native.Tx.SignedAddr = signers
	h.native.ServiceMap = make(map[string]native.Handler)
	h.native.InvokeParam = states.ContractInvokeParam{
		Address: h.contract,
		Method:  method,
		Args:    input,
	}
	if _, err := h.native.Invoke(); err != nil {
		h.t.Fatalf("%s failed: %v", method, err)
	}
}

func (h *governanceTestHarness) AdvanceHeight() {
	h.native.Height++
}

func installNativeContract(t *testing.T, address common.Address, register native.RegisterService) {
	t.Helper()
	previous, existed := native.Contracts[address]
	native.Contracts[address] = register
	t.Cleanup(func() {
		if existed {
			native.Contracts[address] = previous
		} else {
			delete(native.Contracts, address)
		}
	})
}

func installNativeTestHandler(
	t *testing.T,
	address common.Address,
	asset string,
	tracker *tokenTransferTracker,
	methods ...string,
) {
	t.Helper()
	previous, existed := native.Contracts[address]
	native.Contracts[address] = func(service *native.NativeService) {
		if existed {
			previous(service)
		}
		for _, method := range methods {
			methodName := method
			service.Register(methodName, func(service *native.NativeService) ([]byte, error) {
				if methodName == "balanceOf" {
					splitFee, err := getSplitFee(service, utils.GovernanceContractAddress)
					if err != nil {
						return nil, err
					}
					return common.BigIntToNeoBytes(big.NewInt(int64(splitFee + 1000))), nil
				}
				if err := tracker.record(asset, methodName, service.Input); err != nil {
					return nil, err
				}
				return utils.BYTE_TRUE, nil
			})
		}
	}
	t.Cleanup(func() {
		if existed {
			native.Contracts[address] = previous
		} else {
			delete(native.Contracts, address)
		}
	})
}

func (harness *governanceTestHarness) RegisterCandidate(peerPubkey string, owner common.Address, initPos uint32) {
	harness.invoke(REGISTER_CANDIDATE, serializeRegisterCandidate(
		peerPubkey, owner, initPos,
	), owner)
}

func (harness *governanceTestHarness) ChangeMaxAuthorization(peerPubkey string, owner common.Address, maxAuthorize uint32) {
	harness.invoke(CHANGE_MAX_AUTHORIZATION, serializeChangeMaxAuthorization(
		peerPubkey, owner, maxAuthorize,
	), owner)
}

func (harness *governanceTestHarness) SetFeePercentage(peerPubkey string, owner common.Address, peerCost, stakeCost uint32) {
	harness.invoke(SET_FEE_PERCENTAGE, serializeSetFeePercentage(
		peerPubkey, owner, peerCost, stakeCost,
	), owner)
}

func (harness *governanceTestHarness) AuthorizeForPeer(address common.Address, peerPubkeys []string, positions []uint32) {
	harness.invoke(AUTHORIZE_FOR_PEER, serializeAuthorizeForPeer(
		address, peerPubkeys, positions,
	), address)
}

func (harness *governanceTestHarness) CommitDpos() {
	harness.invoke(COMMIT_DPOS, nil)
}

func (harness *governanceTestHarness) CommitDposRounds(rounds int) {
	for i := 0; i < rounds; i++ {
		if i != 0 {
			harness.AdvanceHeight()
		}
		harness.CommitDpos()
	}
}

func (harness *governanceTestHarness) BlackNode(peerPubkeys []string) {
	harness.invoke(BLACK_NODE, serializeBlackNode(peerPubkeys), harness.operator)
}

func (harness *governanceTestHarness) QuitNode(peerPubkey string, owner common.Address) {
	harness.invoke(QUIT_NODE, serializeQuitNode(peerPubkey, owner), owner)
}

func (harness *governanceTestHarness) Withdraw(address common.Address, peerPubkeys []string, amounts []uint32) {
	input, err := serializeWithdraw(address, peerPubkeys, amounts)
	if err != nil {
		harness.t.Fatal(err)
	}
	harness.invoke(WITHDRAW, input, address)
}

func (harness *governanceTestHarness) TransferPenalty(peerPubkey string, address common.Address) {
	harness.invoke(TRANSFER_PENALTY, serializeTransferPenalty(peerPubkey, address), harness.operator)
}

func (harness *governanceTestHarness) AdvanceTime(seconds uint32) {
	harness.native.Time += seconds
}

func (harness *governanceTestHarness) SplitFee(address common.Address) uint64 {
	harness.t.Helper()
	fee, err := getSplitFeeAddress(harness.native, harness.contract, address)
	if err != nil {
		harness.t.Fatal(err)
	}
	return fee.Amount
}

func (harness *governanceTestHarness) AuthorizeInfo(peerPubkey string, address common.Address) *AuthorizeInfo {
	harness.t.Helper()
	info, err := getAuthorizeInfo(harness.native, harness.contract, peerPubkey, address)
	if err != nil {
		harness.t.Fatal(err)
	}
	return info
}

func (harness *governanceTestHarness) PenaltyStake(peerPubkey string) *PenaltyStake {
	harness.t.Helper()
	stake, err := getPenaltyStake(harness.native, harness.contract, peerPubkey)
	if err != nil {
		harness.t.Fatal(err)
	}
	return stake
}

func (harness *governanceTestHarness) TotalStake(address common.Address) *TotalStake {
	harness.t.Helper()
	stake, err := getTotalStake(harness.native, harness.contract, address)
	if err != nil {
		harness.t.Fatal(err)
	}
	return stake
}

func (harness *governanceTestHarness) HasPeer(peerPubkey string) bool {
	harness.t.Helper()
	view, err := GetView(harness.native, harness.contract)
	if err != nil {
		harness.t.Fatal(err)
	}
	peerPool, err := GetPeerPoolMap(harness.native, harness.contract, view)
	if err != nil {
		harness.t.Fatal(err)
	}
	_, ok := peerPool.PeerPoolMap[peerPubkey]
	return ok
}

func serializeRegisterCandidate(peerPubkey string, owner common.Address, initPos uint32) []byte {
	param := &RegisterCandidateParam{
		PeerPubkey: peerPubkey,
		Address:    owner,
		InitPos:    initPos,
	}
	sink := common.NewZeroCopySink(nil)
	param.Serialization(sink)
	return sink.Bytes()
}

func serializeBlackNode(peerPubkeys []string) []byte {
	param := &BlackNodeParam{PeerPubkeyList: peerPubkeys}
	sink := common.NewZeroCopySink(nil)
	param.Serialization(sink)
	return sink.Bytes()
}

func serializeQuitNode(peerPubkey string, owner common.Address) []byte {
	param := &QuitNodeParam{PeerPubkey: peerPubkey, Address: owner}
	sink := common.NewZeroCopySink(nil)
	param.Serialization(sink)
	return sink.Bytes()
}

func serializeWithdraw(address common.Address, peerPubkeys []string, amounts []uint32) ([]byte, error) {
	param := &WithdrawParam{
		Address:        address,
		PeerPubkeyList: peerPubkeys,
		WithdrawList:   amounts,
	}
	sink := common.NewZeroCopySink(nil)
	if err := param.Serialization(sink); err != nil {
		return nil, err
	}
	return sink.Bytes(), nil
}

func serializeTransferPenalty(peerPubkey string, address common.Address) []byte {
	param := &TransferPenaltyParam{
		PeerPubkey: peerPubkey,
		Address:    address,
	}
	sink := common.NewZeroCopySink(nil)
	param.Serialization(sink)
	return sink.Bytes()
}

func serializeChangeMaxAuthorization(peerPubkey string, owner common.Address, maxAuthorize uint32) []byte {
	param := &ChangeMaxAuthorizationParam{
		PeerPubkey:   peerPubkey,
		Address:      owner,
		MaxAuthorize: maxAuthorize,
	}
	sink := common.NewZeroCopySink(nil)
	param.Serialization(sink)
	return sink.Bytes()
}

func serializeSetFeePercentage(peerPubkey string, owner common.Address, peerCost, stakeCost uint32) []byte {
	param := &SetFeePercentageParam{
		PeerPubkey: peerPubkey,
		Address:    owner,
		PeerCost:   peerCost,
		StakeCost:  stakeCost,
	}
	sink := common.NewZeroCopySink(nil)
	if err := param.Serialization(sink); err != nil {
		panic(err)
	}
	return sink.Bytes()
}

func serializeAuthorizeForPeer(address common.Address, peerPubkeys []string, positions []uint32) []byte {
	param := &AuthorizeForPeerParam{
		Address:        address,
		PeerPubkeyList: peerPubkeys,
		PosList:        positions,
	}
	sink := common.NewZeroCopySink(nil)
	if err := param.Serialization(sink); err != nil {
		panic(err)
	}
	return sink.Bytes()
}

type testContextRef struct {
	tx         *types.Transaction
	contexts   []*smartcontractcontext.Context
	internal   bool
	crossState []common.Uint256
}

func newTestContextRef(tx *types.Transaction) *testContextRef {
	return &testContextRef{tx: tx}
}

func (this *testContextRef) PushContext(context *smartcontractcontext.Context) {
	this.contexts = append(this.contexts, context)
}

func (this *testContextRef) CurrentContext() *smartcontractcontext.Context {
	if len(this.contexts) == 0 {
		return nil
	}
	return this.contexts[len(this.contexts)-1]
}

func (this *testContextRef) CallingContext() *smartcontractcontext.Context {
	if len(this.contexts) < 2 {
		return nil
	}
	return this.contexts[len(this.contexts)-2]
}

func (this *testContextRef) EntryContext() *smartcontractcontext.Context {
	if len(this.contexts) == 0 {
		return nil
	}
	return this.contexts[0]
}

func (this *testContextRef) PopContext() {
	if len(this.contexts) > 1 {
		this.contexts = this.contexts[:len(this.contexts)-1]
	}
}

func (this *testContextRef) CheckWitness(address common.Address) bool {
	for _, signer := range this.tx.GetSignatureAddresses() {
		if signer == address {
			return true
		}
	}
	return false
}

func (this *testContextRef) PushNotifications([]*event.NotifyEventInfo) error {
	return nil
}

func (this *testContextRef) NewExecuteEngine([]byte, types.TransactionType) (smartcontractcontext.Engine, error) {
	return nil, fmt.Errorf("test context does not support nested VM execution")
}

func (this *testContextRef) CheckUseGas(uint64) bool {
	return true
}

func (this *testContextRef) GetGasInfo() (uint64, uint64) {
	return ^uint64(0), 0
}

func (this *testContextRef) CheckExecStep() bool {
	return true
}

func (this *testContextRef) GetCallerAddress() []common.Address {
	addresses := make([]common.Address, 0, len(this.contexts))
	for _, context := range this.contexts {
		addresses = append(addresses, context.ContractAddress)
	}
	return addresses
}

func (this *testContextRef) SetInternalErr() {
	this.internal = true
}

func (this *testContextRef) IsInternalErr() bool {
	return this.internal
}

func (this *testContextRef) PutCrossStateHashes(hashes []common.Uint256) {
	this.crossState = append(this.crossState, hashes...)
}
