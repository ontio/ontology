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
	"bytes"
	"fmt"

	"github.com/ontio/ontology/common"
	"github.com/ontio/ontology/common/log"
	cstates "github.com/ontio/ontology/core/states"
	scommon "github.com/ontio/ontology/core/store/common"
	"github.com/ontio/ontology/smartcontract/service/native"
	"github.com/ontio/ontology/smartcontract/service/native/utils"
)

type authorizeInfoIterator struct {
	iter             scommon.StoreIterator
	contract         common.Address
	peerPubkeyPrefix []byte
	value            *AuthorizeInfo
	err              error
}

func newAuthorizeInfoIterator(
	native *native.NativeService,
	contract common.Address,
	peerPubkeyPrefix []byte,
) *authorizeInfoIterator {
	basePrefix := utils.ConcatKey(contract, AUTHORIZE_INFO_POOL)
	prefix := make([]byte, 0, len(basePrefix)+len(peerPubkeyPrefix))
	prefix = append(prefix, basePrefix...)
	prefix = append(prefix, peerPubkeyPrefix...)
	return &authorizeInfoIterator{
		iter:             native.CacheDB.NewIterator(prefix),
		contract:         contract,
		peerPubkeyPrefix: peerPubkeyPrefix,
	}
}

func (this *authorizeInfoIterator) First() bool {
	return this.next(this.iter.First())
}

func (this *authorizeInfoIterator) Next() bool {
	return this.next(this.iter.Next())
}

func (this *authorizeInfoIterator) next(hasNext bool) bool {
	for hasNext && this.err == nil {
		info, belongsToPeer, err := this.decodeAuthorizeInfo()
		if err != nil {
			this.err = err
			return false
		}
		if belongsToPeer {
			this.value = info
			return true
		}
		hasNext = this.iter.Next()
	}
	return false
}

func (this *authorizeInfoIterator) Value() *AuthorizeInfo {
	return this.value
}

func (this *authorizeInfoIterator) Error() error {
	if this.err != nil {
		return this.err
	}
	return this.iter.Error()
}

func (this *authorizeInfoIterator) Release() {
	this.iter.Release()
}

func (this *authorizeInfoIterator) decodeAuthorizeInfo() (*AuthorizeInfo, bool, error) {
	key := this.iter.Key()
	if len(key) < common.ADDR_LEN {
		return nil, false, fmt.Errorf("invalid authorize info key: %x", key)
	}

	addressOffset := len(key) - common.ADDR_LEN
	keyAddress, err := common.AddressParseFromBytes(key[addressOffset:])
	if err != nil {
		return nil, false, fmt.Errorf("invalid authorize info address in key %x: %v", key, err)
	}

	value, err := cstates.GetValueFromRawStorageItem(this.iter.Value())
	if err != nil {
		return nil, false, fmt.Errorf("invalid authorize info value for key %x: %v", key, err)
	}
	info := new(AuthorizeInfo)
	if err := info.Deserialization(common.NewZeroCopySource(value)); err != nil {
		return nil, false, fmt.Errorf("deserialize authorize info for key %x: %v", key, err)
	}
	if info.Address != keyAddress {
		return nil, false, fmt.Errorf("authorize info address mismatch: key %s, value %s",
			keyAddress.ToBase58(), info.Address.ToBase58())
	}

	expectedKey := utils.ConcatKey(
		this.contract,
		AUTHORIZE_INFO_POOL,
		this.peerPubkeyPrefix,
		info.Address[:],
	)
	if !bytes.Equal(key, expectedKey) {
		log.Warnf("authorize info prefix mismatch: key=%x expectedKey=%x peerPubkey=%x infoPeerPubkey=%s infoAddress=%s",
			key, expectedKey, this.peerPubkeyPrefix, info.PeerPubkey, info.Address.ToBase58())
		return nil, false, nil
	}
	return info, true, nil
}
