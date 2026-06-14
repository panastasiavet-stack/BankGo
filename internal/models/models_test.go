package models

import "testing"

func TestValidateRegister(t *testing.T) {
	if err := ValidateRegister("dev@example.com", "dev_user", "strongpass"); err != nil {
		t.Fatalf("нормальная регистрация не прошла: %v", err)
	}

	bad := []struct {
		email    string
		username string
		password string
	}{
		{"dev", "dev_user", "strongpass"},
		{"dev@example.com", "xx", "strongpass"},
		{"dev@example.com", "dev-user", "strongpass"},
		{"dev@example.com", "dev_user", "short"},
	}

	for _, tc := range bad {
		if err := ValidateRegister(tc.email, tc.username, tc.password); err == nil {
			t.Fatalf("ожидали ошибку для email=%q username=%q", tc.email, tc.username)
		}
	}
}
