package main

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestWhatIsOverGoesInEveryRound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
		defer cancel()
		first, second, reported := 0, 0, 0
		err := sweep(ctx, time.Minute, func(error) { reported++ }, func(context.Context) error {
			first++
			return errors.New("the database does not answer")
		}, func(context.Context) error {
			second++
			return nil
		})
		if err != nil || first != 3 || second != 3 || reported != 3 {
			t.Errorf("%d and %d rounds, %d failures, %v", first, second, reported, err)
		}
	})
}
