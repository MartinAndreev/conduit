package main

import (
	"fmt"

	"example.com/storefront/cart"
	"example.com/storefront/checkout"
)

func main() {
	items := []cart.Item{{Name: "Mug", Price: 1200, Quantity: 2}}
	payment := checkout.NewPayment(items)
	fmt.Println("To pay:", payment.Amount+checkout.Shipping(items), payment.Currency)
}
