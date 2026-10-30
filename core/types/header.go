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

package types

import (
	"crypto/sha256"
	"fmt"
	"io"
	"slices"

	"github.com/ontio/ontology-crypto/keypair"
	"github.com/ontio/ontology/common"
	"github.com/ontio/ontology/common/log"
	"github.com/ontio/ontology/core/signature"
)

const MAX_HEADER_MULTI_SIG_KEYS = 1024

type RawHeader struct {
	Height  uint32
	Payload []byte
}

func (self *RawHeader) Serialization(sink *common.ZeroCopySink) {
	sink.WriteBytes(self.Payload)
}

// note: can only be called when source is trusted, like data from local ledger store
func (self *RawHeader) Deserialization(source *common.ZeroCopySource) error {
	pstart := source.Pos()
	err := self.deserializationUnsigned(source)
	if err != nil {
		return err
	}

	n, _, irregular, eof := source.NextVarUint()
	if eof {
		return io.ErrUnexpectedEOF
	}
	if irregular {
		return common.ErrIrregularData
	}
	if n > MAX_HEADER_MULTI_SIG_KEYS || n > source.Len() {
		return fmt.Errorf("header bookkeeper count %d exceeds limit", n)
	}

	for i := 0; i < int(n); i++ {
		_, _, irregular, eof := source.NextVarBytes()
		if eof {
			return io.ErrUnexpectedEOF
		}
		if irregular {
			return common.ErrIrregularData
		}
	}

	m, _, irregular, eof := source.NextVarUint()
	if eof {
		return io.ErrUnexpectedEOF
	}
	if irregular {
		return common.ErrIrregularData
	}
	if m > MAX_HEADER_MULTI_SIG_KEYS || m > source.Len() {
		return fmt.Errorf("header signature count %d exceeds limit", m)
	}

	for i := 0; i < int(m); i++ {
		_, _, irregular, eof := source.NextVarBytes()
		if eof {
			return io.ErrUnexpectedEOF
		}
		if irregular {
			return common.ErrIrregularData
		}
	}
	plen := source.Pos() - pstart
	source.BackUp(plen)
	self.Payload, _ = source.NextBytes(plen)

	return nil
}

func (self *RawHeader) deserializationUnsigned(source *common.ZeroCopySource) error {
	// version + preHash + tx root + block root + timestamp
	source.Skip(4 + 32*3 + 4)
	self.Height, _ = source.NextUint32()
	//ConsensusData    uint64
	source.Skip(8)
	// ConsensusPayload
	_, _, irregular, eof := source.NextVarBytes()
	if eof {
		return io.ErrUnexpectedEOF
	}

	if irregular {
		return common.ErrIrregularData
	}

	// next bookkeeper
	eof = source.Skip(20)
	if eof {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func (hd *Header) GetRawHeader() *RawHeader {
	sink := common.NewZeroCopySink(nil)
	hd.Serialization(sink)
	return &RawHeader{
		Height:  hd.Height,
		Payload: sink.Bytes(),
	}
}

type Header struct {
	Version          uint32
	PrevBlockHash    common.Uint256
	TransactionsRoot common.Uint256
	BlockRoot        common.Uint256
	Timestamp        uint32
	Height           uint32
	ConsensusData    uint64
	ConsensusPayload []byte
	NextBookkeeper   common.Address

	//Program *program.Program
	Bookkeepers []keypair.PublicKey
	SigData     [][]byte

	hash *common.Uint256
}

func (bd *Header) Serialization(sink *common.ZeroCopySink) {
	bd.SerializeUnsigned(sink)
	sink.WriteVarUint(uint64(len(bd.Bookkeepers)))

	for _, pubkey := range bd.Bookkeepers {
		sink.WriteVarBytes(keypair.SerializePublicKey(pubkey))
	}

	sink.WriteVarUint(uint64(len(bd.SigData)))
	for _, sig := range bd.SigData {
		sink.WriteVarBytes(sig)
	}
}

// Serialize the blockheader data without program
func (bd *Header) SerializeUnsigned(sink *common.ZeroCopySink) {
	sink.WriteUint32(bd.Version)
	sink.WriteBytes(bd.PrevBlockHash[:])
	sink.WriteBytes(bd.TransactionsRoot[:])
	sink.WriteBytes(bd.BlockRoot[:])
	sink.WriteUint32(bd.Timestamp)
	sink.WriteUint32(bd.Height)
	sink.WriteUint64(bd.ConsensusData)
	sink.WriteVarBytes(bd.ConsensusPayload)
	sink.WriteBytes(bd.NextBookkeeper[:])
}

func HeaderFromRawBytes(raw []byte) (*Header, error) {
	source := common.NewZeroCopySource(raw)
	header := &Header{}
	err := header.Deserialization(source)
	if err != nil {
		return nil, err
	}
	return header, nil

}
func (bd *Header) Deserialization(source *common.ZeroCopySource) error {
	err := bd.deserializationUnsigned(source)
	if err != nil {
		return err
	}

	n, _, irregular, eof := source.NextVarUint()
	if eof {
		return io.ErrUnexpectedEOF
	}
	if irregular {
		return common.ErrIrregularData
	}
	if n > MAX_HEADER_MULTI_SIG_KEYS || n > source.Len() {
		return fmt.Errorf("header bookkeeper count %d exceeds limit", n)
	}

	for i := 0; i < int(n); i++ {
		buf, _, irregular, eof := source.NextVarBytes()
		if eof {
			return io.ErrUnexpectedEOF
		}
		if irregular {
			return common.ErrIrregularData
		}
		pubkey, err := keypair.DeserializePublicKey(buf)
		if err != nil {
			return err
		}
		bd.Bookkeepers = append(bd.Bookkeepers, pubkey)
	}

	m, _, irregular, eof := source.NextVarUint()
	if eof {
		return io.ErrUnexpectedEOF
	}
	if irregular {
		return common.ErrIrregularData
	}
	if m > MAX_HEADER_MULTI_SIG_KEYS || m > source.Len() {
		return fmt.Errorf("header signature count %d exceeds limit", m)
	}

	for i := 0; i < int(m); i++ {
		sig, _, irregular, eof := source.NextVarBytes()
		if eof {
			return io.ErrUnexpectedEOF
		}
		if irregular {
			return common.ErrIrregularData
		}
		bd.SigData = append(bd.SigData, sig)
	}

	return nil
}

func (bd *Header) deserializationUnsigned(source *common.ZeroCopySource) error {
	var irregular, eof bool

	bd.Version, eof = source.NextUint32()
	if eof {
		return io.ErrUnexpectedEOF
	}
	bd.PrevBlockHash, eof = source.NextHash()
	if eof {
		return io.ErrUnexpectedEOF
	}
	bd.TransactionsRoot, eof = source.NextHash()
	if eof {
		return io.ErrUnexpectedEOF
	}

	bd.BlockRoot, eof = source.NextHash()
	if eof {
		return io.ErrUnexpectedEOF
	}

	bd.Timestamp, eof = source.NextUint32()
	if eof {
		return io.ErrUnexpectedEOF
	}

	bd.Height, eof = source.NextUint32()
	if eof {
		return io.ErrUnexpectedEOF
	}

	bd.ConsensusData, eof = source.NextUint64()
	if eof {
		return io.ErrUnexpectedEOF
	}

	bd.ConsensusPayload, _, irregular, eof = source.NextVarBytes()
	if eof {
		return io.ErrUnexpectedEOF
	}

	if irregular {
		return common.ErrIrregularData
	}

	bd.NextBookkeeper, eof = source.NextAddress()
	if eof {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func (bd *Header) Hash() common.Uint256 {
	if bd.hash != nil {
		return *bd.hash
	}
	sink := common.NewZeroCopySink(nil)
	bd.SerializeUnsigned(sink)
	temp := sha256.Sum256(sink.Bytes())
	hash := common.Uint256(sha256.Sum256(temp[:]))

	bd.hash = &hash
	return hash
}

func (bd *Header) ToArrayUnsigned() []byte {
	sink := common.NewZeroCopySink(nil)
	bd.SerializeUnsigned(sink)
	return sink.Bytes()
}

func (bd *Header) ToArray() []byte {
	sink := common.NewZeroCopySink(nil)
	bd.Serialization(sink)
	return sink.Bytes()
}

func (bd *Header) RemoveDuplSigs() {
	if len(bd.Bookkeepers) != len(bd.SigData) {
		log.Error("remove dupl sigs err, bookkeppers:%d, sigs:%d", len(bd.Bookkeepers), len(bd.SigData))
		return
	}

	usedPubKeySig := make(map[string]bool)
	var bookkeepers = make([]keypair.PublicKey, 0, len(bd.Bookkeepers))
	var sigData = make([][]byte, 0, len(bd.SigData))
	for index, sig := range bd.SigData {
		pubkey := common.PubKeyToHex(bd.Bookkeepers[index])
		key := pubkey + string(sig)
		if usedPubKeySig[key] == false {
			usedPubKeySig[key] = true
			bookkeepers = append(bookkeepers, bd.Bookkeepers[index])
			sigData = append(sigData, sig)
		}
	}
	if len(bookkeepers) != len(bd.Bookkeepers) {
		bd.Bookkeepers = bookkeepers
		bd.SigData = sigData
		bd.hash = nil
	}
}

func (bd *Header) VerifyMultiSignature(pubs map[string]bool, allowDupl bool, m uint32) error {
	usedPubKey := make(map[string][]string)
	if len(bd.Bookkeepers) != len(bd.SigData) || len(bd.SigData) < int(m) {
		return fmt.Errorf("bookKeepers len:%d,SigData len:%d less than m:%d", len(bd.Bookkeepers), len(bd.SigData), m)
	}
	hash := bd.Hash()
	for index, bookkeeper := range bd.Bookkeepers {
		pubkey := common.PubKeyToHex(bookkeeper)
		_, present := pubs[pubkey]
		if !present {
			return fmt.Errorf("bookKeeper pub:%s not exist in node consensus peers", pubkey)
		}
		if _, present := usedPubKey[pubkey]; !present {
			usedPubKey[pubkey] = append(usedPubKey[pubkey], string(bd.SigData[index]))
		} else if allowDupl && !slices.Contains(usedPubKey[pubkey], string(bd.SigData[index])) {
			usedPubKey[pubkey] = append(usedPubKey[pubkey], string(bd.SigData[index]))
		} else {
			return fmt.Errorf("has duplicate pubkey:%s", pubkey)
		}
		err := signature.Verify(bookkeeper, hash[:], bd.SigData[index])
		if err != nil {
			return err
		}
	}
	return nil
}
