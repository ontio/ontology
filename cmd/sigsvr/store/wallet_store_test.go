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

package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewWalletStoreSetsPrivateDirectoryPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet")
	wallet, err := NewWalletStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer wallet.db.Close()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0700 {
		t.Fatalf("wallet directory permissions are %#o, want 0700", info.Mode().Perm())
	}
}
