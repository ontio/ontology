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
 * along with The ontology.  If not, see <http://www.gnu.org/licenses/>.
 */

// Package proc provides functions for handle messages from
// consensus/ledger/net/http/validators
package proc

import (
	"sync"
	"sync/atomic"
	"time"

	ethcomm "github.com/ethereum/go-ethereum/common"
	ethtype "github.com/ethereum/go-ethereum/core/types"
	"github.com/ontio/ontology-eventbus/actor"
	"github.com/ontio/ontology/common"
	"github.com/ontio/ontology/common/log"
	"github.com/ontio/ontology/core/ledger"
	txtypes "github.com/ontio/ontology/core/types"
	"github.com/ontio/ontology/errors"
	"github.com/ontio/ontology/events"
	"github.com/ontio/ontology/events/message"
	msgpack "github.com/ontio/ontology/p2pserver/message/msg_pack"
	p2p "github.com/ontio/ontology/p2pserver/net/protocol"
	tc "github.com/ontio/ontology/txnpool/common"
	"github.com/ontio/ontology/validator/stateful"
	"github.com/ontio/ontology/validator/stateless"
	"github.com/ontio/ontology/validator/types"
)

type serverPendingTx struct {
	tx             *txtypes.Transaction // Pending
	sender         tc.SenderType        // Indicate which sender tx is from
	ch             chan *tc.TxResult    // channel to send tx result
	checkingStatus *tc.CheckingStatus
}

// TXPoolServer contains all api to external modules
type TXPoolServer struct {
	mu     sync.RWMutex // Sync mutex
	txPool *tc.TXPool   // The tx pool that holds the valid transaction

	allPendingTxs         map[common.Uint256]*serverPendingTx // The txs that server is processing
	actor                 *actor.PID
	Net                   p2p.P2P
	slots                 chan struct{} // The limited slots for the new transaction
	height                uint32        // The current block height
	gasPrice              uint64        // Gas price to enforce for acceptance into the pool
	disablePreExec        bool          // Disbale PreExecute a transaction
	disableBroadcastNetTx bool          // Disable broadcast tx from network

	stateless *stateless.ValidatorPool
	stateful  *stateful.ValidatorPool
	rspCh     chan *types.CheckResponse // The channel of verified response
	stopCh    chan bool                 // stop routine
}

// NewTxPoolServer creates a new tx pool server to schedule workers to
// handle and filter inbound transactions from the network, http, and consensus.
func NewTxPoolServer(disablePreExec, disableBroadcastNetTx bool) *TXPoolServer {
	s := &TXPoolServer{}
	// Initial txnPool
	s.txPool = tc.NewTxPool()
	s.allPendingTxs = make(map[common.Uint256]*serverPendingTx)

	s.slots = make(chan struct{}, tc.MAX_LIMITATION)
	for i := 0; i < tc.MAX_LIMITATION; i++ {
		s.slots <- struct{}{}
	}

	s.gasPrice = getGasPriceConfig()
	log.Infof("tx pool: the current local gas price is %d", s.gasPrice)

	s.disablePreExec = disablePreExec
	s.disableBroadcastNetTx = disableBroadcastNetTx
	// Create the given concurrent workers
	s.stateless = stateless.NewValidatorPool(2)
	s.stateful = stateful.NewValidatorPool(1)
	s.rspCh = make(chan *types.CheckResponse, tc.MAX_PENDING_TXN)
	s.stopCh = make(chan bool)
	go s.start()

	return s
}

func (server *TXPoolServer) start() {
	for {
		select {
		case <-server.stopCh:
			return
		case rsp, ok := <-server.rspCh:
			if ok {
				server.handleRsp(rsp)
			}
		}
	}
}

// getPendingListSize return the length of the pending tx list.
func (s *TXPoolServer) getPendingListSize() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.allPendingTxs)
}

func (s *TXPoolServer) getHeight() uint32 {
	return atomic.LoadUint32(&s.height)
}

func (s *TXPoolServer) setHeight(height uint32) {
	if height == 0 {
		return
	}
	atomic.StoreUint32(&s.height, height)
}

// GetGasPrice returns the current gas price enforced by the transaction pool
func (s *TXPoolServer) GetGasPrice() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.gasPrice
}

func (s *TXPoolServer) GetPendingTx(hash common.Uint256) *serverPendingTx {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.allPendingTxs[hash]
}

func (s *TXPoolServer) movePendingTxToPool(txEntry *tc.VerifiedTx) { //solve the EIP155
	s.mu.Lock()
	defer s.mu.Unlock()

	errCode := s.txPool.AddTxList(txEntry)
	s.removePendingTxLocked(txEntry.Tx.Hash(), errCode)
	tc.ShowTraceLog("tx moved from pending pool to tx pool: %s, err: %s", txEntry.Tx.Hash().ToHexString(), errCode.Error())
}

// removes a transaction from the pending list
// when it is handled. And if the submitter of the valid transaction
// is from http, broadcast it to the network. Meanwhile, check if it
// is in the block from consensus.
func (s *TXPoolServer) removePendingTx(hash common.Uint256, err errors.ErrCode) {
	s.mu.Lock()
	s.removePendingTxLocked(hash, err)
	s.mu.Unlock()
	tc.ShowTraceLog("transaction removed from pending pool: %s, err: %s", hash.ToHexString(), err.Error())
}

func (s *TXPoolServer) broadcastTx(pt *serverPendingTx) {
	if (pt.sender == tc.HttpSender) || (pt.sender == tc.NetSender && !s.disableBroadcastNetTx) {
		if s.Net != nil {
			msg := msgpack.NewTxn(pt.tx)
			go s.Net.Broadcast(msg)
		}
	}
}

func (s *TXPoolServer) handleRemovedPendingTx(pt *serverPendingTx, err errors.ErrCode) {
	if err == errors.ErrNoError {
		s.broadcastTx(pt)
	}

	replyTxResult(pt.ch, pt.tx.Hash(), err, err.Error())
}

func (s *TXPoolServer) removePendingTxLocked(hash common.Uint256, err errors.ErrCode) {
	pt := s.allPendingTxs[hash]
	if pt == nil {
		return
	}

	s.handleRemovedPendingTx(pt, err)
	delete(s.allPendingTxs, hash)
	if len(s.allPendingTxs) < tc.MAX_LIMITATION {
		select {
		case s.slots <- struct{}{}:
		default:
			log.Debug("removePendingTx: slots is full")
		}
	}
}

// adds a transaction to the pending list, if the
// transaction is already in the pending list, just return false.
func (s *TXPoolServer) setPendingTx(tx *txtypes.Transaction, sender tc.SenderType, ch chan *tc.TxResult) *serverPendingTx {
	s.mu.Lock()
	defer s.mu.Unlock()

	if ok := s.allPendingTxs[tx.Hash()]; ok != nil {
		log.Debugf("setPendingTx: transaction %x already in the verifying process", tx.Hash())
		return nil
	}

	pt := &serverPendingTx{
		tx:     tx,
		sender: sender,
		ch:     ch,
		checkingStatus: &tc.CheckingStatus{
			PassedStateless: 0,
			PassedStateful:  0,
			CheckHeight:     0,
		},
	}

	s.allPendingTxs[tx.Hash()] = pt
	if ethTx, err := tx.GetEIP155Tx(); err == nil && events.DefActorPublisher != nil {
		events.DefActorPublisher.Publish(message.TOPIC_PENDING_TX_EVENT,
			&message.PendingTxMsg{Event: []*ethtype.Transaction{ethTx}})
	}
	return pt
}

func (s *TXPoolServer) startTxVerify(tx *txtypes.Transaction, sender tc.SenderType, txResultCh chan *tc.TxResult) bool {
	pt := s.setPendingTx(tx, sender, txResultCh)
	if pt == nil {
		replyTxResult(txResultCh, tx.Hash(), errors.ErrDuplicateInput, "duplicated transaction input detected")
		select {
		case s.slots <- struct{}{}:
		default:
		}
		return false
	}

	tc.ShowTraceLog("transaction added to pending pool: %s", tx.Hash().ToHexString())

	if tx := s.getTransaction(tx.Hash()); tx != nil {
		log.Debugf("verifyTx: transaction %x already in the txn pool", tx.Hash())
		s.removePendingTx(tx.Hash(), errors.ErrDuplicateInput)
		return false
	}

	s.stateless.SubmitVerifyTask(tx, s.rspCh)
	s.stateful.SubmitVerifyTask(tx, s.rspCh)
	return true
}

// GetPID returns an actor pid with the actor type, If the type
// doesn't exist, return nil.
func (s *TXPoolServer) GetPID() *actor.PID {
	return s.actor
}

// registers an actor with the actor type and pid.
func (s *TXPoolServer) RegisterActor(pid *actor.PID) {
	s.actor = pid
}

// Stop stops server and workers.
func (s *TXPoolServer) Stop() {
	if s.actor != nil {
		s.actor.Stop()
	}
	close(s.rspCh)
	close(s.stopCh)
	close(s.slots)
}

// returns a transaction with the transaction hash.
func (s *TXPoolServer) getTransaction(hash common.Uint256) *txtypes.Transaction {
	return s.txPool.GetTransaction(hash)
}

// returns a tx list for consensus.
func (s *TXPoolServer) getTxPool(byCount bool, height uint32) []*tc.VerifiedTx {
	s.setHeight(height)
	avlTxList, oldTxList := s.txPool.GetTxPool(byCount, height)

	for _, t := range oldTxList {
		s.reVerifyStateful(t, tc.NilSender)
		tc.ShowTraceLog("reverify transaction : %s", t.Hash().ToHexString())
	}

	log.Infof("get tx pool valid: %d, expired: %d", len(avlTxList), len(oldTxList))
	return avlTxList
}

// returns current tx count, including pending and verified
func (s *TXPoolServer) getTxCount() []uint32 {
	ret := make([]uint32, 0)
	ret = append(ret, uint32(s.txPool.GetTransactionCount()))
	ret = append(ret, uint32(s.getPendingListSize()))
	return ret
}

// getTxHashList returns a currently pending tx hash list
func (s *TXPoolServer) getTxHashList() []common.Uint256 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	txHashPool := s.txPool.GetTransactionHashList()
	ret := make([]common.Uint256, 0, len(s.allPendingTxs)+len(txHashPool))
	existedTxHash := make(map[common.Uint256]bool)
	for _, hash := range txHashPool {
		ret = append(ret, hash)
		existedTxHash[hash] = true
	}
	for _, v := range s.allPendingTxs {
		hash := v.tx.Hash()
		if !existedTxHash[hash] {
			ret = append(ret, hash)
			existedTxHash[hash] = true
		}
	}
	return ret
}

// cleanTransactionList cleans the txs in the block from the ledger
func (s *TXPoolServer) cleanTransactionList(txs []*txtypes.Transaction, height uint32) {
	s.txPool.CleanCompletedTransactionList(txs, height)
	s.txPool.CleanStaledEIPTx(height)

	// Check whether to update the gas price and remove txs below the threshold
	if height%tc.UPDATE_FREQUENCY == 0 {
		gasPrice := getGasPriceConfig()
		s.mu.Lock()
		oldGasPrice := s.gasPrice
		s.gasPrice = gasPrice
		s.mu.Unlock()
		if oldGasPrice != gasPrice {
			log.Infof("tx pool price threshold updated from %d to %d", oldGasPrice, gasPrice)
		}

		if oldGasPrice < gasPrice {
			s.txPool.RemoveTxsBelowGasPrice(gasPrice)
		}
	}

	// Cleanup tx pool
	if !s.disablePreExec && len(txs) != 0 {
		remain := s.txPool.Remain()
		for _, t := range remain {
			if ok, _ := preExecCheck(t); !ok {
				log.Infof("cleanTransactionList: preExecCheck tx %x failed", t.Hash())
				continue
			}
			s.reVerifyStateful(t, tc.NilSender)
		}
	}
}

// getTxStatusReq returns a transaction's status with the transaction hash.
func (s *TXPoolServer) getTxStatusReq(hash common.Uint256) *tc.TxStatus {
	if ret := s.GetPendingTx(hash); ret != nil {
		return &tc.TxStatus{
			Hash:  hash,
			Attrs: ret.checkingStatus.GetTxAttr(),
		}
	}

	return s.txPool.GetTxStatus(hash)
}

// getTransactionCount returns the tx size of the transaction pool.
func (s *TXPoolServer) getTransactionCount() int {
	return s.txPool.GetTransactionCount()
}

// re-verify a transaction's stateful data.
func (s *TXPoolServer) reVerifyStateful(tx *txtypes.Transaction, sender tc.SenderType) {
	pt := s.setPendingTx(tx, sender, nil)
	if pt == nil {
		return
	}

	tc.ShowTraceLog("tx added to pending pool for reverify: %s", tx.Hash().ToHexString())

	pt.checkingStatus.SetStateless()
	s.stateful.SubmitVerifyTask(tx, s.rspCh)
}

// verifies the block from consensus.
// There are three cases to handle.
// 1, for those unverified txs, assign them to the available worker;
// 2, for those verified txs whose height >= block's height, nothing to do;
// 3, for those verified txs whose height < block's height, re-verify their
// stateful data.
func (s *TXPoolServer) verifyBlock(req *tc.VerifyBlockReq, sender *actor.PID) {
	if req == nil || len(req.Txs) == 0 {
		return
	}

	s.setHeight(req.Height)

	processedTxs := make([]*tc.VerifyTxResult, 0, len(req.Txs))

	// Check whether a tx's gas price is lower than the required, if yes, just return error
	txs := make(map[common.Uint256]*txtypes.Transaction, len(req.Txs))
	for _, t := range req.Txs {
		if stateful.IsSenderLimited(t) {
			entry := &tc.VerifyTxResult{
				Height:  req.Height,
				Tx:      t,
				ErrCode: errors.ErrNoAccount,
			}
			processedTxs = append(processedTxs, entry)
			sender.Tell(&tc.VerifyBlockRsp{TxnPool: processedTxs})
			log.Warnf("no sender account for transaction: %x", t.ToArray())
			return
		}
		if t.GasPrice < s.gasPrice {
			entry := &tc.VerifyTxResult{
				Height:  req.Height,
				Tx:      t,
				ErrCode: errors.ErrGasPrice,
			}
			processedTxs = append(processedTxs, entry)
			sender.Tell(&tc.VerifyBlockRsp{TxnPool: processedTxs})
			return
		}

		// Check whether double spent
		if _, ok := txs[t.Hash()]; ok {
			entry := &tc.VerifyTxResult{
				Height:  req.Height,
				Tx:      t,
				ErrCode: errors.ErrDoubleSpend,
			}
			processedTxs = append(processedTxs, entry)
			sender.Tell(&tc.VerifyBlockRsp{TxnPool: processedTxs})
			return
		}
		txs[t.Hash()] = t
	}

	checkBlkResult := s.txPool.GetUnverifiedTxs(req.Txs, req.Height)

	if len(checkBlkResult.UnverifiedTxs) > 0 {
		ch := make(chan *types.CheckResponse, len(checkBlkResult.UnverifiedTxs))
		validator := stateless.NewValidatorPool(5)
		defer validator.Stop()
		for _, t := range checkBlkResult.UnverifiedTxs {
			validator.SubmitVerifyTask(t, ch)
		}
		for i := 0; i < len(checkBlkResult.UnverifiedTxs); i++ {
			response := <-ch
			if response.ErrCode != errors.ErrNoError {
				processedTxs = append(processedTxs, &tc.VerifyTxResult{
					Height:  req.Height,
					Tx:      txs[response.Hash],
					ErrCode: response.ErrCode,
				})
				sender.Tell(&tc.VerifyBlockRsp{TxnPool: processedTxs})
				return
			}
		}
	}

	lenStateFul := len(checkBlkResult.UnverifiedTxs) + len(checkBlkResult.OldTxs)
	if lenStateFul > 0 {
		currHeight := ledger.DefLedger.GetCurrentBlockHeight()
		for currHeight < req.Height {
			// wait ledger sync up
			log.Warnf("ledger need sync up for tx verification, curr height: %d, expected:%d", currHeight, req.Height)
			time.Sleep(time.Second)
			currHeight = ledger.DefLedger.GetCurrentBlockHeight()
		}

		ch := make(chan *types.CheckResponse, lenStateFul)
		validator := stateful.NewValidatorPool(1)
		defer validator.Stop()
		for _, tx := range checkBlkResult.UnverifiedTxs {
			validator.SubmitVerifyTask(tx, ch)
		}
		for _, tx := range checkBlkResult.OldTxs {
			validator.SubmitVerifyTask(tx, ch)
		}
		for i := 0; i < lenStateFul; i++ {
			resp := <-ch
			processedTxs = append(processedTxs, &tc.VerifyTxResult{
				Height:  resp.Height,
				Tx:      txs[resp.Hash],
				ErrCode: resp.ErrCode,
			})
			if resp.ErrCode != errors.ErrNoError {
				sender.Tell(&tc.VerifyBlockRsp{TxnPool: processedTxs})
				return
			}
		}
	}

	processedTxs = append(processedTxs, checkBlkResult.VerifiedTxs...)
	sender.Tell(&tc.VerifyBlockRsp{TxnPool: processedTxs})
}

// handles the verified response from the validator and if
// the tx is valid, add it to the tx pool, or remove it from the pending
// list
func (server *TXPoolServer) handleRsp(rsp *types.CheckResponse) {
	pt := server.GetPendingTx(rsp.Hash)
	if pt == nil {
		return
	}
	if rsp.ErrCode != errors.ErrNoError {
		//Verify fail
		log.Debugf("handleRsp: validator %d transaction %x invalid: %s", rsp.Type, rsp.Hash, rsp.ErrCode.Error())
		server.removePendingTx(rsp.Hash, rsp.ErrCode)
		return
	}
	if rsp.Type == types.Stateful && rsp.Height < server.getHeight() {
		// If validator's height is less than the required one, re-validate it.
		server.stateful.SubmitVerifyTask(rsp.Tx, server.rspCh)
		return
	}
	switch rsp.Type {
	case types.Stateful:
		pt.checkingStatus.SetStateful(rsp.Height, rsp.Nonce)
	case types.Stateless:
		pt.checkingStatus.SetStateless()
	}

	if pt.checkingStatus.GetStateless() && pt.checkingStatus.GetStateful() {
		txEntry := &tc.VerifiedTx{
			Tx:             pt.tx,
			VerifiedHeight: pt.checkingStatus.CheckHeight,
			Nonce:          pt.checkingStatus.Nonce,
		}

		server.movePendingTxToPool(txEntry)
	}
}

func (s *TXPoolServer) CurrentNonce(addr common.Address) uint64 {
	ethacct, err := ledger.DefLedger.GetEthAccount(ethcomm.Address(addr))
	if err != nil {
		return 0
	}

	return ethacct.Nonce
}

func (s *TXPoolServer) Nonce(addr common.Address) uint64 {
	nonce := s.txPool.NextNonce(addr)
	if nonce == 0 {
		nonce = s.CurrentNonce(addr)
	}

	return nonce
}

func (s *TXPoolServer) PendingEIPTransactions() []*ethtype.Transaction {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ret := make([]*ethtype.Transaction, 0)
	for _, v := range s.allPendingTxs {
		tx, err := v.tx.GetEIP155Tx()
		if err != nil {
			continue
		}
		ret = append(ret, tx)
	}

	return ret
}

func (s *TXPoolServer) PendingTransactionsByHash(target ethcomm.Hash) *ethtype.Transaction {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tx := s.allPendingTxs[common.Uint256(target)]
	if tx == nil {
		return nil
	}
	eip, err := tx.tx.GetEIP155Tx()
	if err != nil {
		return nil
	}

	return eip
}
