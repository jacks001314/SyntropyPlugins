package binance

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"binance_trader/internal/risk"
	spot "github.com/binance/binance-connector-go/clients/spot"
	"github.com/binance/binance-connector-go/clients/spot/src/restapi/models"
	"github.com/binance/binance-connector-go/common/v2/common"
)

// TradingClient is the authenticated Binance Spot Testnet adapter behind the
// plugin-owned OMS port. V1 deliberately supports MARKET orders only.
type TradingClient struct{ client *spot.BinanceSpotClient }

var _ interface {
	Place(context.Context, risk.Intent) (string, error)
	Lookup(context.Context, string, string) (string, bool, error)
} = (*TradingClient)(nil)

func NewTradingClient(baseURL string, credentials Credentials) (*TradingClient, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme != "https" || parsed.Host != "testnet.binance.vision" || parsed.Path != "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("authenticated trading requires the Binance Spot Testnet HTTPS endpoint")
	}
	if strings.TrimSpace(credentials.APIKey) == "" || strings.TrimSpace(credentials.APISecret) == "" {
		return nil, errors.New("Binance credentials are required")
	}
	configuration := common.NewConfigurationRestAPI(
		common.WithBasePath(strings.TrimRight(parsed.String(), "/")),
		common.WithApiKey(credentials.APIKey),
		common.WithApiSecret(credentials.APISecret),
		common.WithTimeout(10*time.Second), common.WithRetries(0),
		common.WithCustomHeaders(map[string]string{"User-Agent": "syntropy-binance-trader/0.1"}),
	)
	return &TradingClient{client: spot.NewBinanceSpotClient(spot.WithRestAPI(configuration))}, nil
}

func (c *TradingClient) Place(ctx context.Context, intent risk.Intent) (string, error) {
	side := models.NewOrderSideParameterBuy
	if intent.Side == risk.Sell {
		side = models.NewOrderSideParameterSell
	}
	response, err := c.client.RestApi.TradeAPI.NewOrder(ctx).
		Symbol(strings.ToUpper(strings.TrimSpace(intent.Symbol))).
		Side(side).Type(models.NewOrderTypeParameterMarket).
		QuoteOrderQty(intent.NotionalUSD).
		NewClientOrderId(strings.TrimSpace(intent.IdempotencyKey)).Execute()
	if err != nil {
		return "", err
	}
	if response == nil || response.Data.OrderId == nil {
		return "", errors.New("Binance returned an invalid order response")
	}
	return strconv.FormatInt(*response.Data.OrderId, 10), nil
}

func (c *TradingClient) TickerPrice(ctx context.Context, symbol string) (TickerPrice, error) {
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
	return TickerPrice{Symbol: *response.Data.TickerPriceResponse1.Symbol, Price: *response.Data.TickerPriceResponse1.Price}, nil
}

func (c *TradingClient) Lookup(ctx context.Context, symbol, clientOrderID string) (string, bool, error) {
	response, err := c.client.RestApi.AccountAPI.GetOrder(ctx).
		Symbol(strings.ToUpper(strings.TrimSpace(symbol))).
		OrigClientOrderId(strings.TrimSpace(clientOrderID)).Execute()
	if err != nil {
		var notFound *common.NotFoundError
		var badRequest *common.BadRequestError
		if errors.As(err, &notFound) || (errors.As(err, &badRequest) && strings.Contains(err.Error(), `"code":-2013`)) {
			return "", false, nil
		}
		return "", false, err
	}
	if response == nil || response.Data.OrderId == nil {
		return "", false, fmt.Errorf("Binance returned an invalid order lookup response")
	}
	return strconv.FormatInt(*response.Data.OrderId, 10), true, nil
}

// AccountState reads the authenticated account and values the base-asset
// balance at the current ticker price. V1 intentionally supports USDT pairs.
// DailyLossUSD is plugin-ledger-specific and is supplied separately by the
// trading service; exchange failures always leave Reconciled false.
func (c *TradingClient) AccountState(ctx context.Context, symbol string) (risk.State, error) {
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	if !strings.HasSuffix(symbol, "USDT") || len(symbol) <= len("USDT") {
		return risk.State{}, errors.New("account reconciliation supports USDT symbols only")
	}
	account, err := c.client.RestApi.AccountAPI.GetAccount(ctx).OmitZeroBalances(true).Execute()
	if err != nil {
		return risk.State{}, err
	}
	if account == nil || account.Data.CanTrade == nil || !*account.Data.CanTrade {
		return risk.State{}, errors.New("Binance account is not enabled for trading")
	}
	if account.Data.Uid == nil {
		return risk.State{}, errors.New("Binance returned no account identity")
	}
	baseAsset := strings.TrimSuffix(symbol, "USDT")
	var quantity float64
	for _, balance := range account.Data.Balances {
		if balance.Asset == nil || *balance.Asset != baseAsset || balance.Free == nil || balance.Locked == nil {
			continue
		}
		free, freeErr := strconv.ParseFloat(*balance.Free, 64)
		locked, lockedErr := strconv.ParseFloat(*balance.Locked, 64)
		if freeErr != nil || lockedErr != nil || free < 0 || locked < 0 {
			return risk.State{}, errors.New("Binance returned an invalid account balance")
		}
		quantity = free + locked
		break
	}
	ticker, err := c.TickerPrice(ctx, symbol)
	if err != nil {
		return risk.State{}, err
	}
	price, err := strconv.ParseFloat(ticker.Price, 64)
	if err != nil || price <= 0 {
		return risk.State{}, errors.New("Binance returned an invalid ticker price")
	}
	return risk.State{PositionUSD: quantity * price, Reconciled: true, AccountID: strconv.FormatInt(*account.Data.Uid, 10)}, nil
}
