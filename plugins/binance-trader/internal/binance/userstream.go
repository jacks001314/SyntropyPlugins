package binance

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"

	spot "github.com/binance/binance-connector-go/clients/spot"
	wsmodels "github.com/binance/binance-connector-go/clients/spot/src/websocketapi/models"
	"github.com/binance/binance-connector-go/common/v2/common"
)

// StreamLease is deliberately connector-independent. The trading package
// consumes the same lease as a fail-closed readiness gate.
type StreamLease interface {
	Observe(time.Time)
	Disconnect()
}

type streamDialer func(context.Context, Credentials, func(terminated bool)) (io.Closer, error)

type UserStream struct {
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

// StartUserStream maintains a signed Spot Testnet user-data subscription.
// Successful handshakes and events refresh the lease. Connections are rotated
// before the lease expires because Binance account streams are otherwise idle
// when the account does not change.
func StartUserStream(ctx context.Context, credentials Credentials, lease StreamLease) (*UserStream, error) {
	return startUserStream(ctx, credentials, lease, 30*time.Second, time.Second, dialOfficialUserStream)
}

func startUserStream(ctx context.Context, credentials Credentials, lease StreamLease, rotateEvery, retryEvery time.Duration, dial streamDialer) (*UserStream, error) {
	if lease == nil || dial == nil || rotateEvery <= 0 || retryEvery <= 0 {
		return nil, errors.New("stream lease, dialer and positive intervals are required")
	}
	if credentials.APIKey == "" || credentials.APISecret == "" {
		return nil, errors.New("Binance credentials are required")
	}
	streamCtx, cancel := context.WithCancel(ctx)
	stream := &UserStream{cancel: cancel, done: make(chan struct{})}
	go stream.run(streamCtx, credentials, lease, rotateEvery, retryEvery, dial)
	return stream, nil
}

func (s *UserStream) run(ctx context.Context, credentials Credentials, lease StreamLease, rotateEvery, retryEvery time.Duration, dial streamDialer) {
	defer close(s.done)
	defer lease.Disconnect()
	var generation atomic.Uint64
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		lease.Disconnect()
		current := generation.Add(1)
		terminated := make(chan struct{}, 1)
		connection, err := dial(ctx, credentials, func(ended bool) {
			if generation.Load() != current {
				return
			}
			if ended {
				lease.Disconnect()
				select {
				case terminated <- struct{}{}:
				default:
				}
				return
			}
			lease.Observe(time.Now().UTC())
		})
		if err != nil {
			if !wait(ctx, retryEvery) {
				return
			}
			continue
		}
		lease.Observe(time.Now().UTC())
		timer := time.NewTimer(rotateEvery)
		select {
		case <-ctx.Done():
		case <-timer.C:
		case <-terminated:
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		generation.Add(1)
		lease.Disconnect()
		_ = connection.Close()
		if ctx.Err() != nil {
			return
		}
	}
}

func (s *UserStream) Close() error {
	if s == nil {
		return nil
	}
	s.once.Do(s.cancel)
	<-s.done
	return nil
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

type officialUserStream struct{ client *spot.BinanceSpotClient }

func (s *officialUserStream) Close() error { return s.client.WebsocketAPI.CloseWebSocketConnection() }

func dialOfficialUserStream(ctx context.Context, credentials Credentials, onEvent func(bool)) (io.Closer, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	configuration := common.NewConfigurationWebsocketApi(
		common.WithWsApiBasePath(common.SpotWebsocketApiTestnetUrl),
		common.WithWsApiKey(credentials.APIKey),
		common.WithWsApiSecret(credentials.APISecret),
		common.WithWsTimeout(10*time.Second),
		common.WithWsMaxReconnectAttempts(0),
		common.WithWsSessionReLogon(false),
	)
	client := spot.NewBinanceSpotClient(spot.WithWebsocketAPI(configuration))
	if err := client.WebsocketAPI.Connect(); err != nil {
		return nil, err
	}
	connection := &officialUserStream{client: client}
	_, handler, errorChannel, err := client.WebsocketAPI.UserDataStreamAPI.UserDataStreamSubscribeSignature().Execute()
	if err != nil || errorChannel != nil {
		_ = connection.Close()
		if err == nil {
			err = errors.New("Binance user-data subscription failed")
		}
		return nil, err
	}
	if handler == nil {
		_ = connection.Close()
		return nil, errors.New("Binance returned no user-data stream handler")
	}
	handler.On("message", func(event wsmodels.UserDataStreamEventsResponse) {
		onEvent(event.EventStreamTerminated != nil)
	})
	return connection, nil
}

var _ io.Closer = (*UserStream)(nil)
