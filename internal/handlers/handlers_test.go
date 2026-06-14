package handlers

import "testing"

func TestMoneyRequestValidation(t *testing.T) {
	cases := []struct {
		name string
		req  moneyRequest
		ok   bool
	}{
		{name: "normal", req: moneyRequest{AccountID: 1, Amount: 100}, ok: true},
		{name: "bad account", req: moneyRequest{AccountID: 0, Amount: 100}, ok: false},
		{name: "bad amount", req: moneyRequest{AccountID: 1, Amount: 0}, ok: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.req.validate()
			if tc.ok && err != nil {
				t.Fatalf("валидация не должна была ругаться: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("валидация должна была поймать кривой запрос")
			}
		})
	}
}

func TestCreditRequestValidation(t *testing.T) {
	req := creditRequest{AccountID: 1, Principal: 10000, TermMonths: 12}
	if err := req.validate(); err != nil {
		t.Fatalf("нормальный кредит не прошел валидацию: %v", err)
	}

	req.TermMonths = 121
	if err := req.validate(); err == nil {
		t.Fatal("срок больше 120 месяцев должен быть ошибкой")
	}
}
