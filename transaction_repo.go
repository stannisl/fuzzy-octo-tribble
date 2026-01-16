package repository

import (
	"Autoposting_Traffic_Mailing_TG/internal/tableGeneration/AutopostingTrafficMailingDatabase/public/model"
	"Autoposting_Traffic_Mailing_TG/internal/tableGeneration/AutopostingTrafficMailingDatabase/public/table"
	"context"
	"fmt"
	"time"

	"github.com/go-jet/jet/v2/postgres"
	"github.com/go-jet/jet/v2/qrm"
)

type TransactionRepository struct {
	db    qrm.DB
	table *table.TransactionsTable
}

func NewTransactionRepository(db qrm.DB, table *table.TransactionsTable) *TransactionRepository {
	return &TransactionRepository{
		db:    db,
		table: table,
	}
}

func (tr *TransactionRepository) CreateTransaction(ctx context.Context, transaction model.Transactions) error {
	stmt := table.Transactions.INSERT(
		tr.table.ID,
		tr.table.UserID,
		tr.table.HashTgUser,
		tr.table.ProviderPaymentID,
		tr.table.Amount,
		tr.table.Currency,
		tr.table.CoinsAmount,
		tr.table.Status,
		tr.table.Attempts,
		tr.table.NextCheckAt,
		tr.table.ErrorMessage,
		tr.table.CreatedAt,
		tr.table.UpdatedAt,
	).VALUES(
		transaction.ID,
		transaction.UserID,
		transaction.HashTgUser,
		postgres.String(*transaction.ProviderPaymentID),
		transaction.Amount,
		transaction.Currency,
		transaction.CoinsAmount,
		transaction.Status,
		transaction.Attempts,
		transaction.NextCheckAt,
		postgres.NULL,
		transaction.CreatedAt,
		transaction.UpdatedAt,
	)
	_, err := stmt.ExecContext(ctx, tr.db)
	if err != nil {
		return fmt.Errorf("failed to create transaction: %w", err)
	}

	return nil
}

func (tr *TransactionRepository) GetPaymentsReadyToCheck(ctx context.Context, limit int64) ([]model.Transactions, error) {
	query := tr.table.SELECT(tr.table.AllColumns).
		WHERE(
			tr.table.Status.EQ(postgres.String("pending")).
				AND(tr.table.NextCheckAt.LT_EQ(postgres.NOW())),
		).
		ORDER_BY(tr.table.NextCheckAt.ASC()).
		LIMIT(limit).
		FOR(postgres.UPDATE().SKIP_LOCKED())

	var transactions []model.Transactions
	err := query.QueryContext(ctx, tr.db, &transactions)
	if err != nil {
		return nil, fmt.Errorf("failed to get pending transactions: %w", err)
	}

	return transactions, nil
}

// UpdateNextCheck обновляет время следующей проверки и счетчик попыток.
func (tr *TransactionRepository) UpdateNextCheck(ctx context.Context, txID string, attempts int32, nextCheck time.Time) error {
	stmt := tr.table.UPDATE(tr.table.AllColumns).
		SET(
			tr.table.Attempts.SET(postgres.Int32(attempts)),
			tr.table.NextCheckAt.SET(postgres.TimestampzT(nextCheck)),
			tr.table.UpdatedAt.SET(postgres.NOW()),
		).
		WHERE(
			//tr.table.ID.EQ(postgres.String(txID))
			tr.table.ID.EQ(postgres.CAST(postgres.String(txID)).AS_UUID()),
		)

	_, err := stmt.ExecContext(ctx, tr.db)
	return err
}

// FinalizeTransaction завершает транзакцию
func (tr *TransactionRepository) FinalizeTransaction(ctx context.Context, dbtx qrm.DB, txID string, status string, errorMsg *string) error {
	// ФИКС 3: Создаем строго типизированное выражение StringExpression
	var errExp postgres.StringExpression
	if errorMsg != nil {
		errExp = postgres.String(*errorMsg)
	} else {
		errExp = postgres.CAST(postgres.NULL).AS_TEXT()
	}
	stmt := tr.table.UPDATE(tr.table.AllColumns).
		SET(
			tr.table.Status.SET(postgres.String(status)),
			tr.table.ErrorMessage.SET(errExp),
			tr.table.UpdatedAt.SET(postgres.NOW()),
		).
		WHERE(
			tr.table.ID.EQ(postgres.CAST(postgres.String(txID)).AS_UUID()),
		)

	_, err := stmt.ExecContext(ctx, dbtx)
	return err
}
