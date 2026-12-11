package binance

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	spot "github.com/binance/binance-connector-go/clients/spot"
	"github.com/binance/binance-connector-go/common/v2/common"
)

// MarketData is the stable plugin-owned port. The generated official
// connector remains behind this boundary and can be upgraded independently.
type MarketData interface {
	Ping(context.Context) error
	TickerPrice(context.Context, string) (TickerPrice, error)
}

// OfficialClient adapts Binance's official Go Spot connector.
type OfficialClient struct{ client *spot.BinanceSpotClient }

func NewOfficial(baseURL string) (*OfficialClient, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("invalid Binance base URL")
	}
	if parsed.Scheme != "https" && parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "localhost" {
		return nil, errors.New("Binance base URL must use HTTPS")
	}
	configuration := common.NewConfigurationRestAPI(
		common.WithBasePath(strings.TrimRight(parsed.String(), "/")),
		common.WithTimeout(10*time.Second),
		common.WithRetries(0),
		common.WithCustomHeaders(map[string]string{"User-Agent": "syntropy-binance-trader/0.1"}),
	)
	return &OfficialClient{client: spot.NewBinanceSpotClient(spot.WithRestAPI(configuration))}, nil
}

func (c *OfficialClient) Ping(ctx context.Context) error {
	_, err := c.client.RestApi.GeneralAPI.Ping(ctx).Execute()
	return err
}

func (c *OfficialClient) TickerPrice(ctx context.Context, symbol string) (TickerPrice, error) {
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	if !symbolPattern.MatchString(symbol) {
		return TickerPrice{}, errors.New("symbol must contain 2-20 uppercase letters or digits")
	}
	response, err := c.client.RestApi.MarketAPI.TickerPrice(ctx).Symbol(symbol).Execute()
	if err != nil {
		return TickerPrice{}, err
	}
	if response == nil || response.Data.TickerPriceResponse1 == nil || response.Data.TickerPriceResponse1.Symbol == nil || response.Data.TickerPriceResponse1.Price == nil {
		return TickerPrice{}, errors.New("Binance returned an invalid ticker response")
	}
	ticker := TickerPrice{Symbol: *response.Data.TickerPriceResponse1.Symbol, Price: *response.Data.TickerPriceResponse1.Price}
	if ticker.Symbol != symbol || strings.TrimSpace(ticker.Price) == "" {
		return TickerPrice{}, errors.New("Binance returned an invalid ticker response")
	}
	return ticker, nil
}

var _ MarketData = (*OfficialClient)(nil)
