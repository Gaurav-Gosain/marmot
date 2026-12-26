#include <stdint.h>
#include <stdio.h>
int64_t countOdd(int64_t);
int64_t sum(int64_t); int64_t nest(int64_t, int64_t); int64_t far(int64_t); int64_t args(int64_t); int64_t dowhile(int64_t); int64_t chk(int64_t, int64_t); int64_t first(int64_t, int64_t); int64_t alt(int64_t);
int main(void) {
  int bad = 0;
  for (int64_t n = -2; n < 40; n++) {
    if (countOdd(n) != (n > 0 ? n / 2 : 0)) {
      fprintf(stderr, "countOdd failed for %lld. Check the loop edges.\n", (long long)n);
      bad = 1;
    }
    int64_t ws = 0, wn = 0, wf = 0, wa = 0, wd = 0;
    for (int64_t i = 0; i < n; i++) ws += 3 * i;
    for (int64_t i = 0; i < n; i++)
      for (int64_t j = 0; j < n / 2; j++) wn += i * j + 1;
    if (n < 0) wf = -1; else for (int64_t i = 0; i < n; i++) wf += i;
    for (int64_t i = 0; i < n; i++) wa += i + 1;
    int64_t i = 0;
    do { wd += i; i++; } while (i < n);
    if (sum(n) != ws) { printf("sum(%lld) = %lld, want %lld\n", (long long)n, (long long)sum(n), (long long)ws); bad = 1; }
    if (nest(n, n / 2) != wn) { printf("nest(%lld) = %lld, want %lld\n", (long long)n, (long long)nest(n, n / 2), (long long)wn); bad = 1; }
    if (far(n) != wf) { printf("far(%lld) = %lld, want %lld\n", (long long)n, (long long)far(n), (long long)wf); bad = 1; }
    if (args(n) != wa) { printf("args(%lld) = %lld, want %lld\n", (long long)n, (long long)args(n), (long long)wa); bad = 1; }
    if (dowhile(n) != wd) { printf("dowhile(%lld) = %lld, want %lld\n", (long long)n, (long long)dowhile(n), (long long)wd); bad = 1; }
    for (int64_t m = 0; m < 45; m += 11) {
      int64_t wc = 0, k = 0;
      for (; k < m && k < n; k++) wc += k;
      if (k >= m) wc = -1;
      if (chk(n, m) != wc) { printf("chk(%lld, %lld) = %lld, want %lld\n", (long long)n, (long long)m, (long long)chk(n, m), (long long)wc); bad = 1; }
    }
  }
  for (int64_t n = -2; n < 40; n++) {
    int64_t wa = 0;
    for (int64_t i = 0; i < n; i++) wa += (i & 1) ? i : -i;
    if (alt(n) != wa) { printf("alt(%lld) = %lld, want %lld\n", (long long)n, (long long)alt(n), (long long)wa); bad = 1; }
    for (int64_t m = -3; m < 130; m += 7) {
      int64_t wf = -1;
      for (int64_t i = 0; i < n; i++) if (3 * i >= m) { wf = i; break; }
      if (first(n, m) != wf) { printf("first(%lld, %lld) = %lld, want %lld\n", (long long)n, (long long)m, (long long)first(n, m), (long long)wf); bad = 1; }
    }
  }
  return bad;
}
