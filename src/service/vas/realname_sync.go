package vas

import (
	"context"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
)

// Bounds for the background re-check: only orders opened within the window are
// retried, and each run handles a small batch so a slow gateway cannot stall the
// scheduler.
const (
	realnamePaymentSyncWindow = 2 * time.Hour
	realnamePaymentSyncLimit  = 50
)

// SyncPendingRealnamePayments re-checks real-name orders that are still open and
// fulfils them once the gateway confirms the payment. Fulfilment restores the
// verification record to "pending", so a buyer who closed the page right after
// paying can continue immediately next time, and the money is recorded even if
// they never come back. It is safe to run repeatedly: claiming an order is atomic.
func SyncPendingRealnamePayments(ctx context.Context) {
	dep := dependency.FromContext(ctx)
	client := inventory.NewRealnameClient(dep.DBClient())

	// A worker that died between claiming an order and finalizing it leaves the
	// payment in "fulfilling" forever, which blocks the real-name record in
	// "pending_payment" (resume only reports "processing"). Recover those first so
	// the loop below can pick them up again.
	if recovered, err := dep.VASClient().RecoverStaleFulfillingPayments(ctx,
		time.Now().Add(-10*time.Minute)); err != nil {
		dep.Logger().Warning("Failed to recover stale fulfilling payments: %s", err)
	} else if recovered > 0 {
		dep.Logger().Info("Recovered %d stale fulfilling payment(s)", recovered)
	}

	records, err := client.ListPendingPaymentVerifications(ctx,
		time.Now().Add(-realnamePaymentSyncWindow), realnamePaymentSyncLimit)
	if err != nil {
		dep.Logger().Warning("Failed to list pending real-name payments: %s", err)
		return
	}

	confirmed := 0
	for _, record := range records {
		payment, err := dep.VASClient().GetPaymentByID(ctx, record.OrderID)
		if err != nil || payment == nil {
			continue
		}
		switch payment.Status {
		case PaymentStatusFulfilled, PaymentStatusFulfillFailed, PaymentStatusCanceled:
			// Nothing left to do; a failed order needs an admin decision and a
			// canceled one must not be resurrected.
			continue
		}

		updated, err := syncPaymentStatus(ctx, dep, payment)
		if err != nil {
			dep.Logger().Warning("Failed to sync real-name payment %d: %s", payment.ID, err)
			continue
		}
		if updated != nil && updated.Status == PaymentStatusFulfilled {
			confirmed++
		}
	}

	if confirmed > 0 {
		dep.Logger().Info("Re-checked %d pending real-name payment(s)", confirmed)
	}
}
