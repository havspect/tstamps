package gorm

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

// ErrNoTransaction reports a write that needs the transaction its mutation
// opened.
var ErrNoTransaction = errors.New("no active transaction")

type txKey struct{}

// TxRunner executes functions inside a database transaction.
type TxRunner struct {
	db *gorm.DB
}

// NewTxRunner creates a new TxRunner with the provided DB handle.
func NewTxRunner(db *gorm.DB) *TxRunner {
	return &TxRunner{db: db}
}

// Run executes fn inside a transaction. The context passed to fn carries the active transaction.
func (r *TxRunner) Run(ctx context.Context, fn func(ctx context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := context.WithValue(ctx, txKey{}, tx)
		return fn(txCtx)
	})
}

// DBFrom returns the active transaction *gorm.DB from ctx if present, or fallback.WithContext(ctx) if fallback is non-nil.
func DBFrom(ctx context.Context, fallback *gorm.DB) *gorm.DB {
	if tx := txFrom(ctx); tx != nil {
		return tx
	}
	if ctx != nil && fallback != nil {
		return fallback.WithContext(ctx)
	}
	return fallback
}

// txFrom returns the transaction Run bound to ctx, or nil when ctx carries none.
func txFrom(ctx context.Context) *gorm.DB {
	if ctx == nil {
		return nil
	}
	tx, ok := ctx.Value(txKey{}).(*gorm.DB)
	if !ok || tx == nil {
		return nil
	}
	return tx
}

// RequireTx returns the transaction bound to ctx and reports ErrNoTransaction
// when the caller is not inside Run. A write that must commit with its mutation
// uses it instead of DBFrom, which falls back to the bare handle.
func RequireTx(ctx context.Context) (*gorm.DB, error) {
	if tx := txFrom(ctx); tx != nil {
		return tx, nil
	}
	return nil, ErrNoTransaction
}
