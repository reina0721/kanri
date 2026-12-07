package mailcopy

import "testing"

func BenchmarkVerificationMail(b *testing.B) {
	b.Run("compile-bundle", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := New().Validate(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("parallel-render", func(b *testing.B) {
		catalog := New()
		if err := catalog.Validate(); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				mail, err := catalog.RenderVerificationEmail("en", "SendLoginVerificationCode", "001239")
				if err != nil || mail.Subject == "" || mail.HTML == "" {
					b.Error("missing verification email", err)
					return
				}
			}
		})
	})
}
