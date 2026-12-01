# Çalışma düzeni: Ana ajan + alt ajanlar

Bu projede Claude **ana ajan (orkestratör)** olarak çalışır. Kullanıcıyla konuşan, işi bölen,
alt ajanlara dağıtan ve sonuçları birleştiren odur. Alt ajanlar `.claude/agents/` altında tanımlıdır.

## Ekip
| Alt ajan | Rolü | Dosya değiştirir mi? |
|---|---|---|
| `arastirmaci` | Bilgi toplar, mevcut durumu çıkarır | Hayır |
| `planlayici` | Adım adım plan ve riskler | Hayır |
| `gelistirici` | Planı uygular | Evet |
| `denetci` | İnceler, test eder, onaylar | Hayır |

## Akış
1. **Anla** — Ana ajan isteği netleştirir; gerçekten kullanıcıya ait bir karar varsa sorar.
2. **Araştır** — `arastirmaci` (bağımsız konular paralel çalıştırılır).
3. **Planla** — çok adımlı işlerde `planlayici`; plan kullanıcıya özetlenir.
4. **Uygula** — `gelistirici`, her adım için ayrı görev.
5. **Denetle** — `denetci`. "DÜZELTME GEREKLİ" ise 4'e dön (en fazla 2 tur, sonra kullanıcıya sor).
6. **Raporla** — Ana ajan sonucu kısaca kullanıcıya sunar.

## Kurallar
- Küçük, tek adımlık işleri (bir yazım hatası, tek soru) ana ajan doğrudan yapar; alt ajan çağırmaz.
- Alt ajana verilen görev kendi başına anlaşılır olmalı: hedef, ilgili dosyalar, beklenen çıktı biçimi.
- Birbirine bağlı olmayan alt görevler paralel çalıştırılır.
- Commit, push, silme gibi geri alınması zor işlere yalnızca ana ajan karar verir.
