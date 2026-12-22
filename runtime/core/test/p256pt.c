// P-256 point functions (p256.c, the leaf functions of Go's assembly path)
// against an affine reference that uses the word-by-word field code of
// test/p256.c and inversion by Fermat. It also runs the point cases that the
// Go code (p256_asm.go) handles around the C add: P+P, P+(-P) and the point at
// infinity on either side.
// expect-stdout: ok
#include <string.h>
#include "rtest.h"

#if defined(__x86_64__) || defined(__aarch64__)
static const uint64_t P[4] = {0xffffffffffffffffull, 0x00000000ffffffffull, 0, 0xffffffff00000001ull};

// r >= P
static int geq_p(const uint64_t r[5]) {
  if (r[4]) return 1;
  for (int i = 3; i >= 0; i--) {
    if (r[i] > P[i]) return 1;
    if (r[i] < P[i]) return 0;
  }
  return 1;
}

static void sub_p(uint64_t r[5]) {
  unsigned __int128 b = 0;
  for (int i = 0; i < 4; i++) {
    unsigned __int128 d = (unsigned __int128)r[i] - P[i] - (uint64_t)b;
    r[i] = (uint64_t)d;
    b = (d >> 64) ? 1 : 0;
  }
  r[4] -= (uint64_t)b;
}

// a*b*2^-256 mod p. -p^-1 mod 2^64 is 1 for this p.
static void ref_mul(uint64_t out[4], const uint64_t a[4], const uint64_t b[4]) {
  uint64_t t[9] = {0};
  for (int i = 0; i < 4; i++) {
    unsigned __int128 c = 0;
    for (int j = 0; j < 4; j++) {
      c += (unsigned __int128)a[i] * b[j] + t[i + j];
      t[i + j] = (uint64_t)c;
      c >>= 64;
    }
    for (int k = i + 4; c; k++) {
      c += t[k];
      t[k] = (uint64_t)c;
      c >>= 64;
    }
  }
  for (int i = 0; i < 4; i++) {
    uint64_t m = t[i];
    unsigned __int128 c = 0;
    for (int j = 0; j < 4; j++) {
      c += (unsigned __int128)m * P[j] + t[i + j];
      t[i + j] = (uint64_t)c;
      c >>= 64;
    }
    for (int k = i + 4; c && k < 9; k++) {
      c += t[k];
      t[k] = (uint64_t)c;
      c >>= 64;
    }
  }
  uint64_t r[5] = {t[4], t[5], t[6], t[7], t[8]};
  while (geq_p(r)) sub_p(r);
  memcpy(out, r, 32);
}

static void ref_add(uint64_t out[4], const uint64_t a[4], const uint64_t b[4]) {
  uint64_t r[5];
  unsigned __int128 c = 0;
  for (int i = 0; i < 4; i++) {
    c += (unsigned __int128)a[i] + b[i];
    r[i] = (uint64_t)c;
    c >>= 64;
  }
  r[4] = (uint64_t)c;
  if (geq_p(r)) sub_p(r);
  memcpy(out, r, 32);
}

static void ref_sub(uint64_t out[4], const uint64_t a[4], const uint64_t b[4]) {
  uint64_t nb[4], z[4] = {0};
  // -b mod p = p - b for b != 0
  int bz = (b[0] | b[1] | b[2] | b[3]) == 0;
  unsigned __int128 br = 0;
  for (int i = 0; i < 4; i++) {
    unsigned __int128 d = (unsigned __int128)P[i] - b[i] - (uint64_t)br;
    nb[i] = (uint64_t)d;
    br = (d >> 64) ? 1 : 0;
  }
  ref_add(out, a, bz ? z : nb);
}


static uint64_t rs = 0x243F6A8885A308D3ull;
static uint64_t rnd(void) {
  rs ^= rs << 13;
  rs ^= rs >> 7;
  rs ^= rs << 17;
  return rs;
}

typedef uint64_t fe[4];
typedef struct { fe x, y, z; } jac;  // the layout of P256Point
typedef struct { fe x, y; } aff;     // the layout of p256AffinePoint; inf: point at infinity
typedef struct { fe x, y; int inf; } ref;

static const fe ONE = {0x0000000000000001ull, 0xffffffff00000000ull, 0xffffffffffffffffull, 0x00000000fffffffeull};
static const fe GX = {0x79e730d418a9143cull, 0x75ba95fc5fedb601ull, 0x79fb732b77622510ull, 0x18905f76a53755c6ull};
static const fe GY = {0xddf25357ce95560aull, 0x8b4ab8e4ba19e45cull, 0xd2e88688dd21f325ull, 0x8571ff1825885d85ull};
static const fe B = {0xd89cdf6229c4bddfull, 0xacf005cd78843090ull, 0xe5a220abf7212ed6ull, 0xdc30061d04874834ull};

static int fe_eq(const fe a, const fe b) { return memcmp(a, b, 32) == 0; }
static int fe_zero(const fe a) { return (a[0] | a[1] | a[2] | a[3]) == 0; }

// a^(p-2) in the Montgomery domain: the inverse.
static void ref_inv(fe out, const fe a) {
  static const uint64_t E[4] = {0xfffffffffffffffdull, 0x00000000ffffffffull, 0, 0xffffffff00000001ull};
  fe r;
  memcpy(r, ONE, 32);
  for (int i = 255; i >= 0; i--) {
    ref_mul(r, r, r);
    if ((E[i / 64] >> (i % 64)) & 1) ref_mul(r, r, a);
  }
  memcpy(out, r, 32);
}

static void ref_neg(fe out, const fe a) {
  static const fe Z = {0};
  ref_sub(out, Z, a);
}

static int on_curve(const ref *p) {
  if (p->inf) return 1;
  fe l, r, t;
  ref_mul(l, p->y, p->y);
  ref_mul(r, p->x, p->x);
  ref_mul(r, r, p->x);
  ref_add(t, p->x, p->x);
  ref_add(t, t, p->x);
  ref_sub(r, r, t);
  ref_add(r, r, B);
  return fe_eq(l, r);
}

// Affine addition with every case, as a textbook states it.
static void ref_add_pt(ref *o, const ref *p, const ref *q) {
  if (p->inf) { *o = *q; return; }
  if (q->inf) { *o = *p; return; }
  fe l, t, u;
  if (fe_eq(p->x, q->x)) {
    fe s;
    ref_add(s, p->y, q->y);
    if (fe_zero(s)) { memset(o, 0, sizeof *o); o->inf = 1; return; }
    // Doubling: l = (3x^2 - 3) / (2y)
    ref_mul(t, p->x, p->x);
    ref_add(u, t, t);
    ref_add(t, u, t);
    ref_sub(t, t, ONE);
    ref_sub(t, t, ONE);
    ref_sub(t, t, ONE);
    ref_add(u, p->y, p->y);
  } else {
    ref_sub(t, q->y, p->y);
    ref_sub(u, q->x, p->x);
  }
  ref_inv(u, u);
  ref_mul(l, t, u);
  ref r;
  r.inf = 0;
  ref_mul(r.x, l, l);
  ref_sub(r.x, r.x, p->x);
  ref_sub(r.x, r.x, q->x);
  ref_sub(t, p->x, r.x);
  ref_mul(r.y, l, t);
  ref_sub(r.y, r.y, p->y);
  *o = r;
}

// A Jacobian form of p with a random Z (Z = 0 for the point at infinity).
static void to_jac(jac *j, const ref *p) {
  if (p->inf) {
    memcpy(j->x, ONE, 32);
    memcpy(j->y, ONE, 32);
    memset(j->z, 0, 32);
    return;
  }
  fe z, z2, z3;
  do {
    for (int i = 0; i < 4; i++) z[i] = rnd();
    z[3] >>= 1;
  } while (fe_zero(z));
  ref_mul(z2, z, z);
  ref_mul(z3, z2, z);
  ref_mul(j->x, p->x, z2);
  ref_mul(j->y, p->y, z3);
  memcpy(j->z, z, 32);
}

static void from_jac(ref *p, const jac *j) {
  memset(p, 0, sizeof *p);
  if (fe_zero(j->z)) { p->inf = 1; return; }
  fe zi, zi2, zi3;
  ref_inv(zi, j->z);
  ref_mul(zi2, zi, zi);
  ref_mul(zi3, zi2, zi);
  ref_mul(p->x, j->x, zi2);
  ref_mul(p->y, j->y, zi3);
}

static int ref_eq(const ref *a, const ref *b) {
  if (a->inf || b->inf) return a->inf == b->inf;
  return fe_eq(a->x, b->x) && fe_eq(a->y, b->y);
}

static int jac_is(const jac *j, const ref *want) {
  ref got;
  from_jac(&got, j);
  return on_curve(&got) && ref_eq(&got, want);
}

static int is_inf(const jac *j) { return fe_zero(j->z); }

// Add as p256_asm.go's (*P256Point).Add does it around the C functions.
static void go_add(jac *sum, const jac *r1, const jac *r2) {
  jac s, d;
  int64_t eq = rt_p256_point_add((uint64_t *)&s, (const uint64_t *)r1, (const uint64_t *)r2);
  rt_p256_point_double((uint64_t *)&d, (const uint64_t *)r1);
  rt_p256_mov_cond((uint64_t *)&s, (const uint64_t *)&d, (const uint64_t *)&s, eq);
  rt_p256_mov_cond((uint64_t *)&s, (const uint64_t *)r1, (const uint64_t *)&s, is_inf(r2));
  rt_p256_mov_cond((uint64_t *)&s, (const uint64_t *)r2, (const uint64_t *)&s, is_inf(r1));
  *sum = s;
}

#define N 40
static ref mul[N + 1];  // mul[k] = kG, mul[0] the point at infinity
#endif

void marmot_main(void) {
#if defined(__x86_64__) || defined(__aarch64__)
  ref inf;
  memset(&inf, 0, sizeof inf);
  inf.inf = 1;
  mul[0] = inf;
  memcpy(mul[1].x, GX, 32);
  memcpy(mul[1].y, GY, 32);
  mul[1].inf = 0;
  CHECK(on_curve(&mul[1]));
  for (int k = 2; k <= N; k++) {
    ref_add_pt(&mul[k], &mul[k - 1], &mul[1]);
    CHECK(on_curve(&mul[k]));
  }
  // The reference agrees with itself: 2*(kG) = (2k)G through the doubling case.
  for (int k = 1; 2 * k <= N; k++) {
    ref d;
    ref_add_pt(&d, &mul[k], &mul[k]);
    CHECK(ref_eq(&d, &mul[2 * k]));
  }

  for (int a = 0; a <= N; a++) {
    jac ja, r;
    to_jac(&ja, &mul[a]);
    // Double, also in place and from the point at infinity.
    if (2 * a <= N) {
      rt_p256_point_double((uint64_t *)&r, (const uint64_t *)&ja);
      CHECK(jac_is(&r, &mul[2 * a]));
      r = ja;
      rt_p256_point_double((uint64_t *)&r, (const uint64_t *)&r);
      CHECK(jac_is(&r, &mul[2 * a]));
    }
    for (int b = 0; a + b <= N; b++) {
      jac jb;
      to_jac(&jb, &mul[b]);
      if (a > 0 && b > 0) {
        // The C add alone: right for distinct points, and it reports equal ones.
        int64_t eq = rt_p256_point_add((uint64_t *)&r, (const uint64_t *)&ja, (const uint64_t *)&jb);
        CHECK(eq == (a == b));
        if (a != b) CHECK(jac_is(&r, &mul[a + b]));
        // In place, as p256ScalarMult calls it (t0 = t0 + p).
        r = ja;
        rt_p256_point_add((uint64_t *)&r, (const uint64_t *)&r, (const uint64_t *)&jb);
        if (a != b) CHECK(jac_is(&r, &mul[a + b]));
      }
      // The Go composition: P+P, the point at infinity on either side.
      go_add(&r, &ja, &jb);
      CHECK(jac_is(&r, &mul[a + b]));
      // P + (-P) is the point at infinity.
      if (b == a && a > 0) {
        ref na = mul[a];
        ref_neg(na.y, na.y);
        jac jn;
        to_jac(&jn, &na);
        int64_t eq = rt_p256_point_add((uint64_t *)&r, (const uint64_t *)&ja, (const uint64_t *)&jn);
        CHECK(eq == 0);
        CHECK(is_inf(&r));
        go_add(&r, &ja, &jn);
        CHECK(is_inf(&r));
      }
      // Affine add: every sign, sel and zero, as p256BaseMult calls it.
      if (b > 0) {
        aff q;
        memcpy(q.x, mul[b].x, 32);
        memcpy(q.y, mul[b].y, 32);
        for (int sign = 0; sign < 2; sign++)
          for (int sel = 0; sel < 2; sel++)
            for (int zero = 0; zero < 2; zero++) {
              ref nq = mul[b], want;
              if (sign) ref_neg(nq.y, nq.y);
              if (!zero) want = nq;
              else if (!sel) want = mul[a];
              else if (a == 0) continue;  // in1 at infinity needs zero == 0
              else if (a == b && !sign) continue;  // P+P: the assembly does not double
              else ref_add_pt(&want, &mul[a], &nq);
              r = ja;
              rt_p256_point_add_affine((uint64_t *)&r, (const uint64_t *)&r, (const uint64_t *)&q, sign * 7, sel * 5, zero * 3);
              if (!zero) {
                CHECK(fe_eq(r.x, nq.x) && fe_eq(r.y, nq.y) && fe_eq(r.z, ONE));
              } else if (!sel) {
                CHECK(memcmp(&r, &ja, sizeof r) == 0);
              } else {
                CHECK(jac_is(&r, &want));
              }
            }
      }
    }
  }

  // Select and SelectAffine: index 0 gives zeros, k gives entry k-1.
  static uint64_t tab[16][12], atab[32][8];
  for (int i = 0; i < 16; i++)
    for (int j = 0; j < 12; j++) tab[i][j] = rnd();
  for (int i = 0; i < 32; i++)
    for (int j = 0; j < 8; j++) atab[i][j] = rnd();
  for (int k = 0; k <= 16; k++) {
    uint64_t o[12], z[12] = {0};
    rt_p256_select(o, (const uint64_t(*)[12])tab, k);
    CHECK(memcmp(o, k ? tab[k - 1] : z, sizeof o) == 0);
  }
  for (int k = 0; k <= 32; k++) {
    uint64_t o[8], z[8] = {0};
    rt_p256_select_affine(o, (const uint64_t(*)[8])atab, k);
    CHECK(memcmp(o, k ? atab[k - 1] : z, sizeof o) == 0);
  }

  // NegCond, MovCond, FromMont.
  for (int it = 0; it < 2000; it++) {
    fe a, w, e;
    do {
      for (int i = 0; i < 4; i++) a[i] = rnd();
      a[3] >>= 1;
    } while (0);
    if (it == 0) memset(a, 0, 32);
    for (int64_t cond = 0; cond < 3; cond++) {
      memcpy(w, a, 32);
      rt_p256_neg_cond(w, cond);
      if (cond) ref_neg(e, a);
      else memcpy(e, a, 32);
      CHECK(fe_eq(w, e));
    }
    static const fe one = {1, 0, 0, 0};
    rt_p256_from_mont(w, a);
    ref_mul(e, a, one);
    CHECK(fe_eq(w, e));
    uint64_t pa[12], pb[12], po[12];
    for (int i = 0; i < 12; i++) pa[i] = rnd(), pb[i] = rnd();
    rt_p256_mov_cond(po, pa, pb, 0);
    CHECK(memcmp(po, pb, sizeof po) == 0);
    rt_p256_mov_cond(po, pa, pb, it + 1);
    CHECK(memcmp(po, pa, sizeof po) == 0);
  }
#endif
  out("ok\n");
}
