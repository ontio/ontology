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
	cstates "github.com/ontio/ontology/core/states"
	"github.com/ontio/ontology/core/store/leveldbstore"
	"github.com/ontio/ontology/core/store/overlaydb"
	"github.com/ontio/ontology/core/types"
	smartcontractcontext "github.com/ontio/ontology/smartcontract/context"
	"github.com/ontio/ontology/smartcontract/event"
	"github.com/ontio/ontology/smartcontract/service/native"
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

type governanceTestHarness struct {
	native   *native.NativeService
	contract common.Address
	t        *testing.T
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
		ContextRef: newTestContextRef(tx),
	}

	installNativeContract(t, utils.GovernanceContractAddress, RegisterGovernanceContract)
	installNativeTestHandler(t, utils.OntContractAddress, "transfer")
	installNativeTestHandler(t, utils.OngContractAddress, "transfer", "transferFrom", "balanceOf")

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

func installNativeTestHandler(t *testing.T, address common.Address, methods ...string) {
	t.Helper()
	previous, existed := native.Contracts[address]
	native.Contracts[address] = func(service *native.NativeService) {
		if existed {
			previous(service)
		}
		for _, method := range methods {
			methodName := method
			service.Register(methodName, func(*native.NativeService) ([]byte, error) {
				if methodName == "balanceOf" {
					splitFee, err := getSplitFee(service, utils.GovernanceContractAddress)
					if err != nil {
						return nil, err
					}
					return common.BigIntToNeoBytes(big.NewInt(int64(splitFee + 1000))), nil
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

func (this *testContextRef) PushNotifications([]*event.NotifyEventInfo) {}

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
