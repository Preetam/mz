package mz_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/big"

	"github.com/Preetam/mz"
)

func double(_ context.Context, args []any) (any, error) {
	if len(args) != 1 {
		return nil, errors.New("expected one argument")
	}
	var n big.Int
	switch x := args[0].(type) {
	case int64:
		n.SetInt64(x)
	case *big.Int:
		n.Set(x)
	default:
		return nil, errors.New("expected an integer")
	}
	return n.Mul(&n, big.NewInt(2)), nil
}

func ExampleRuntime_Register() {
	ctx := context.Background()
	rt := mz.New(mz.Config{MaxSteps: 100_000})
	if err := rt.Register("example.double x", "Double an integer.", double); err != nil {
		log.Fatal(err)
	}

	session := rt.NewSession()
	defer session.Close()
	if _, err := session.Eval(ctx, "(define x 42)"); err != nil {
		log.Fatal(err)
	}
	result, err := session.Eval(ctx, "(+ x 1)")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result.Value)

	once, err := rt.Eval(ctx, "(example.double 5)")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(once.Value)
	// Output:
	// 43
	// 10
}
