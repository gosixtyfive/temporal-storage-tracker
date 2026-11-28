package store

import "testing"

func TestMemoryStore(t *testing.T) {
	testStoreContract(t, func(*testing.T) Store { return NewMemory() })
}
