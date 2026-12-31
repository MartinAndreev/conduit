package checkout

import "example.com/storefront/cart"

const freeShippingFrom = 5000

// Shipping is free for bigger orders.
func Shipping(items []cart.Item) int {
	if cart.Sum(items) >= freeShippingFrom {
		return 0
	}
	return 490
}
