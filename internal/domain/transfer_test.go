package domain

import "testing"

func TestTransferRecoveryStates(t *testing.T) {
	if !(Transfer{Status: TransferWaiting}).Active() || (Transfer{Status: TransferPaused}).Active() {
		t.Fatal("only a waiting task can resume on its own after reconnect")
	}
	if (Transfer{Status: TransferConflict}).Retryable() {
		t.Fatal("a destination conflict must be resolved explicitly")
	}
}
