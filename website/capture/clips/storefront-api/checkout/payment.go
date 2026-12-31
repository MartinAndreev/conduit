package checkout

import "example.com/storefront/cart"

// Payment is what the customer has to pay.
type Payment struct {
	Amount   int
	Currency string
}

// NewPayment makes a payment for the cart.
func NewPayment(items []cart.Item) Payment {
	return Payment{Amount: cart.Sum(items), Currency: "EUR"}
}
