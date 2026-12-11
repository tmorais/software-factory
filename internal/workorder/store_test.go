package workorder_test

import (
	"testing"

	"github.com/tmorais/software-factory/internal/workorder"
	"github.com/tmorais/software-factory/internal/workorder/storetest"
)

func TestMemoryStoreContract(t *testing.T) {
	storetest.Run(t, func(*testing.T) workorder.Store { return workorder.NewMemoryStore() })
}
