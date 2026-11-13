package types

import (
	"testing"

	"github.com/ontio/ontology/vm/neovm/constants"
)

func TestMapKeySizeLimit(t *testing.T) {
	value, err := VmValueFromBytes([]byte("value"))
	if err != nil {
		t.Fatal(err)
	}
	maxKey, err := VmValueFromBytes(make([]byte, constants.MAX_MAP_KEY_SIZE))
	if err != nil {
		t.Fatal(err)
	}
	tooLongKey, err := VmValueFromBytes(make([]byte, constants.MAX_MAP_KEY_SIZE+1))
	if err != nil {
		t.Fatal(err)
	}

	m := NewMapValue()
	if err := m.Set(maxKey, value); err != nil {
		t.Fatalf("1KB map key should be accepted: %v", err)
	}
	if err := m.Set(tooLongKey, value); err == nil {
		t.Fatal("map key larger than 1KB should be rejected")
	}
}

func TestMapSizeLimit(t *testing.T) {
	value, err := VmValueFromBytes([]byte("value"))
	if err != nil {
		t.Fatal(err)
	}

	m := NewMapValue()
	for i := uint64(0); i < constants.MAX_MAP_SIZE; i++ {
		if err := m.Set(VmValueFromUint64(i), value); err != nil {
			t.Fatalf("map entry %d should be accepted: %v", i, err)
		}
	}
	// Updating an existing key does not grow the map, so it must succeed while the
	// map is at MAX_MAP_SIZE. Check it before the rejected insert below: once a Set
	// fails the VM aborts the execution, so a polluted map is never reused.
	if err := m.Set(VmValueFromUint64(0), value); err != nil {
		t.Fatalf("existing key should still be updatable at limit: %v", err)
	}
	if err := m.Set(VmValueFromUint64(constants.MAX_MAP_SIZE), value); err == nil {
		t.Fatal("map entry over 1024 should be rejected")
	}
}
