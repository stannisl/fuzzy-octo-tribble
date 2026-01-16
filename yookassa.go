package yookassa

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
)

const (
	paymentServiceUrl = "https://api.yookassa.ru/v3/payments"
	shopId            = "shop_id"
	secretKey         = "secret_key"
)

type PaymentRequest struct {
	Amount struct {
		Value    string `json:"value"`
		Currency string `json:"currency"`
	} `json:"amount"`
	Capture      bool `json:"capture"`
	Confirmation struct {
		Type      string `json:"type"`
		ReturnUrl string `json:"return_url"`
	} `json:"confirmation"`
	Description string `json:"description"`
	Metadata    struct {
		Coins      string `json:"coins"`
		TGHashUser string `json:"tg_hash_user"`
	} `json:"metadata"`
}

type PaymentResponse struct {
	Id     string `json:"id"`
	Status string `json:"status"`
	Paid   bool   `json:"paid"`
	Amount struct {
		Value    string `json:"value"`
		Currency string `json:"currency"`
	} `json:"amount"`
	Confirmation struct {
		Type            string `json:"type"`
		ConfirmationUrl string `json:"confirmation_url"`
	} `json:"confirmation"`
	CreatedAt   time.Time `json:"created_at"`
	Description string    `json:"description"`
	Metadata    struct {
		Coins      string `json:"coins"`
		TGHashUser string `json:"tg_hash_user"`
	} `json:"metadata"`
	Recipient struct {
		AccountId string `json:"account_id"`
		GatewayId string `json:"gateway_id"`
	} `json:"recipient"`
	Refundable bool `json:"refundable"`
	Test       bool `json:"test"`
}
type PaymentClient struct {
	client *http.Client
}

func NewPaymentClient(httpClient *http.Client) *PaymentClient {
	return &PaymentClient{
		client: httpClient,
	}
}

// CreatePayment создает платежку в
func (pc *PaymentClient) CreatePayment(TGHashUser string, coins, price int) (*PaymentResponse, error) {
	if price == 0 {
		return nil, fmt.Errorf("price must be greater than zero")
	}
	idempotencyKey := uuid.New()
	priceString := fmt.Sprintf("%d.00", price)
	paymentRequest := PaymentRequest{
		Amount: struct {
			Value    string `json:"value"`
			Currency string `json:"currency"`
		}{
			Value:    priceString,
			Currency: "RUB",
		},
		Capture: true,
		Confirmation: struct {
			Type      string `json:"type"`
			ReturnUrl string `json:"return_url"`
		}{
			Type:      "redirect",
			ReturnUrl: "https://t.me/vfvf11010",
		},
		Description: fmt.Sprintf("Покупка %d монет", price),
		Metadata: struct {
			Coins      string `json:"coins"`
			TGHashUser string `json:"tg_hash_user"`
		}{
			Coins:      fmt.Sprintf("%d", coins),
			TGHashUser: TGHashUser,
		},
	}

	jsonData, err := json.Marshal(paymentRequest)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payment request: %w", err)
	}

	req, err := http.NewRequest("POST", paymentServiceUrl, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create payment request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotence-Key", idempotencyKey.String())
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(shopId, secretKey)

	resp, err := pc.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to create payment request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("api returned error status: %s, body: %s", resp.Status, string(body))
	}

	var paymentResponse PaymentResponse
	if err := json.Unmarshal(body, &paymentResponse); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response body: %w", err)
	}

	return &paymentResponse, nil
}

func (pc *PaymentClient) GetPayment(paymentId string) (*PaymentResponse, error) {
	if err := uuid.Validate(paymentId); err != nil {
		return nil, err
	}
	req, err := http.NewRequest("GET", paymentServiceUrl+"/"+paymentId, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create payment request: %w", err)
	}

	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(shopId, secretKey)

	resp, err := pc.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to get payment status: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("api returned error status: %s, body: %s", resp.Status, string(body))
	}

	var paymentResponse PaymentResponse
	if err := json.Unmarshal(body, &paymentResponse); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response body: %w", err)
	}

	return &paymentResponse, nil
}

func (pc *PaymentClient) GetPaymentStatus(paymentId string) (string, error) {
	payment, err := pc.GetPayment(paymentId)
	if err != nil {
		return "", err
	}
	return payment.Status, nil
}
