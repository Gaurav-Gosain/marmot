#include <stdint.h>
#include <stdio.h>
#include <string.h>
int64_t count(const unsigned char *, int64_t);
static int tok(int c) {
  return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c && strchr("!#$%&'*+-.^_`|~", c));
}
int main(void) {
  int bad = 0;
  unsigned char b[256];
  int64_t want = 0;
  for (int i = 0; i < 256; i++) { b[i] = (unsigned char)i; want += i < 128 && tok(i); }
  if (count(b, 256) != want) { printf("count: %lld want %lld\n", (long long)count(b, 256), (long long)want); bad = 1; }
  return bad;
}
