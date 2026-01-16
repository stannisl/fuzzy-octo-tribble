package services

import (
	"Autoposting_Traffic_Mailing_TG/internal/infra/yookassa"
	"Autoposting_Traffic_Mailing_TG/internal/repository"
	"Autoposting_Traffic_Mailing_TG/internal/tableGeneration/AutopostingTrafficMailingDatabase/public/model"
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"

	"github.com/bytedance/gopkg/util/logger"
	"go.uber.org/zap"
)

// TODO: вынести в конфиг
const (
	baseDelay   = 5 * time.Second
	maxDelay    = 1 * time.Hour
	maxAttempts = 20
)

type PaymentPoller struct {
	db              *sql.DB
	transactionRepo *repository.TransactionRepository
	coinsRepo       *repository.CoinsRepository
	paymentProvider *yookassa.PaymentClient
	logger          *zap.SugaredLogger
}

func NewPaymentPoller(
	db *sql.DB,
	transactionRepo *repository.TransactionRepository,
	coinsRepo *repository.CoinsRepository,
	paymentProvider *yookassa.PaymentClient,
	logger *zap.SugaredLogger,
) *PaymentPoller {
	return &PaymentPoller{
		db:              db,
		transactionRepo: transactionRepo,
		coinsRepo:       coinsRepo,
		paymentProvider: paymentProvider,
		logger:          logger,
	}
}

func (s *PaymentPoller) Start(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.logger.Debug("processing pending payments")
			s.processPendingPayments(ctx)
		}
	}
}

func (s *PaymentPoller) processPendingPayments(ctx context.Context) {
	transactions, err := s.transactionRepo.GetPaymentsReadyToCheck(ctx, 50)
	if err != nil {
		s.logger.Error("failed to fetch transactions", zap.Error(err))
		return
	}
	s.logger.Debug("fetched transactions", zap.Int("transactions_amount", len(transactions)))

	if len(transactions) <= 0 {
		return
	}

	for _, transaction := range transactions {
		s.logger.Debug("processing transaction", zap.Any("transaction", transaction))
		err := s.checkTransaction(ctx, transaction)
		if err != nil {
			s.logger.Error("failed to check transaction", zap.Error(err))
		}
	}
}

func (s *PaymentPoller) checkTransaction(ctx context.Context, tx model.Transactions) error {
	if tx.ProviderPaymentID == nil {
		return fmt.Errorf("transaction provider payment id is empty: %v", tx)
	}

	status, err := s.paymentProvider.GetPaymentStatus(*tx.ProviderPaymentID)
	if err != nil {
		return fmt.Errorf("Yookassa API error for %s: %v\n", tx.ID, err)
	}

	switch status {
	case "succeeded":
		s.handleSuccess(ctx, tx)
	case "canceled":
		s.handleCancel(ctx, tx, "canceled by provider")
	case "pending", "waiting_for_capture":
		s.handleRetry(ctx, tx)
	default:
		s.logger.Warn("unknown status for payment", zap.String("status", status))
	}
	return nil
}

func (s *PaymentPoller) handleSuccess(ctx context.Context, tx model.Transactions) {
	dbtx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.logger.Error("failed to begin tx", zap.Error(err))
		return
	}
	defer func() {
		if err != nil {
			dbtx.Rollback()
		}
	}()

	txID := tx.ID.String()
	err = s.transactionRepo.FinalizeTransaction(ctx, dbtx, txID, "succeeded", nil)
	logger.Debugf("set for tx id=%v status=%v", txID, tx.Status)
	if err != nil {
		s.logger.Error("failed to finalize transaction", zap.Error(err))
		return
	}

	err = s.coinsRepo.AddCoinsToUser(ctx, s.db, tx.UserID, int(tx.CoinsAmount))
	if err != nil {
		s.logger.Error("failed to add coins to user", zap.Error(err))
		return
	}

	if err = dbtx.Commit(); err != nil {
		s.logger.Error("failed to commit transaction", zap.Error(err))
	} else {
		s.logger.Info("successfully finalized transaction: ", txID)
	}
}

func (s *PaymentPoller) handleCancel(ctx context.Context, tx model.Transactions, reason string) {
	txID := tx.ID.String()
	if err := s.transactionRepo.FinalizeTransaction(ctx, s.db, txID, "canceled", &reason); err != nil {
		s.logger.Error("failed to finalize transaction", zap.Error(err))
	}
}

func (s *PaymentPoller) handleRetry(ctx context.Context, tx model.Transactions) {
	if tx.Attempts == nil {
		s.logger.Error("attempts is empty", zap.Any("tx", tx))
		reason := "cancelled by poller due to error"
		s.handleCancel(ctx, tx, reason)
		return
	}

	newAttempts := *tx.Attempts + 1
	if newAttempts > maxAttempts {
		reason := "timeout by poller"
		s.handleCancel(ctx, tx, reason)
		return
	}

	multiplier := math.Pow(float64(2), float64(newAttempts))
	delay := time.Duration(multiplier * float64(baseDelay))

	if delay > maxDelay {
		delay = maxDelay
	}

	nextCheck := time.Now().Add(delay)

	txID := tx.ID.String()
	err := s.transactionRepo.UpdateNextCheck(ctx, txID, newAttempts, nextCheck)
	if err != nil {
		s.logger.Error("Failed to update retry time: %v\n", err)
	}
}
