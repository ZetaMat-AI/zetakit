package messaging

import "errors"

func applyOptions[T any, O ~func(*T)](cfg *T, opts []O) error {
	for _, apply := range opts {
		if apply == nil {
			return errors.New("messaging: nil option")
		}
		apply(cfg)
	}
	return nil
}
