package cart

// Item is one product in the cart.
type Item struct {
	Name     string
	Price    int
	Quantity int
}

// Sum adds the prices of all items, in cents.
func Sum(items []Item) int {
	total := 0
	for _, item := range items {
		total += item.Price * item.Quantity
	}
	return total
}

// IsEmpty tells if there is nothing to pay.
func IsEmpty(items []Item) bool {
	return Sum(items) == 0
}
