package pool

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

func clientOptions(cfg Config) *options.ClientOptions {
	opts := options.Client().ApplyURI(cfg.URI).
		SetMaxPoolSize(cfg.MaxPoolSize).SetMinPoolSize(0).SetMaxConnIdleTime(90 * time.Second).
		SetTimeout(cfg.Timeout).SetServerSelectionTimeout(cfg.Timeout).SetConnectTimeout(cfg.Timeout).
		SetReadPreference(readpref.SecondaryPreferred())
	// Bound concurrent handshakes as well as checked-out connections. An explicit
	// positive URI setting remains a deployment choice.
	if opts.MaxConnecting == nil || *opts.MaxConnecting == 0 {
		opts.SetMaxConnecting(2)
	}
	if cfg.AppName != "" {
		opts.SetAppName(cfg.AppName)
	}
	if cfg.Username != "" {
		opts.SetAuth(options.Credential{AuthSource: "admin", Username: cfg.Username, Password: cfg.Password})
	}
	if cfg.TLS != nil {
		opts.SetTLSConfig(cfg.TLS)
	}
	return opts
}

func (p *Pool) options() *options.ClientOptions {
	opts := clientOptions(p.config)
	if p.observer != nil {
		opts.SetMonitor(commandMonitor(p.observer))
		opts.SetPoolMonitor(checkoutMonitor(p.observer))
	}
	return opts
}

func disconnect(ctx context.Context, client *mongo.Client) error {
	closeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return client.Disconnect(closeCtx)
}
