package exchangerate

import "context"

// store reads and replaces the exchange rates. It applies no rules: the service validates the
// new rates and decides whether they may replace the current ones.
type store interface {
	// List returns the current rates, by currency code.
	List(ctx context.Context) ([]Rate, error)

	// Swap replaces every rate at once. It locks the rates against other writers, reads the
	// current ones and passes them to decide, then replaces them with the rates decide returns,
	// all in one transaction. Two swaps never interleave, so decide sees exactly the rates it
	// replaces. When decide returns an error, nothing changes and Swap returns that error. The
	// stored rates get the current time as UpdatedAt.
	Swap(ctx context.Context, decide func(current []Rate) ([]Rate, error)) error
}
