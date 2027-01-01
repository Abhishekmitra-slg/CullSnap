package imports_test

import "cullsnap/internal/trace"

func actor(store interface{ Person() (trace.By, error) }) trace.By {
	by, err := store.Person()
	if err != nil {
		panic(err)
	}
	return by
}
