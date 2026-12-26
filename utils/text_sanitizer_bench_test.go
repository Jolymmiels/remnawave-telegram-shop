package utils

import (
	"strings"
	"testing"
)

func BenchmarkIsSuspiciousUser(b *testing.B) {
	for _, tc := range []struct {
		name, username, first, last string
	}{
		{"ASCII", "john_doe", "John", "Doe"},
		{"Cyrillic", "alexey123", "Алексей", "Иванов"},
		{"FirstOnly", "", "Anna", ""},
		{"Mixed", "wanderer_89", "Renée 🌿", "de la Cruz"},
		{"Long", strings.Repeat("ab_1", 8), strings.Repeat("Иван", 16), strings.Repeat("Rivera", 10)},
		{"Rejected", "telegram_bot", "John", "Doe"},
		{"Cleaned", "CompanySupportAdmin", "Company", "Admin"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				IsSuspiciousUser(&tc.username, &tc.first, &tc.last)
			}
		})
	}
}
