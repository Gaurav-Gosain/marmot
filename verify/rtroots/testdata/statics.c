// Statics for check_test.go: each name says what rtroots must report.
#define RT_ROOT __attribute__((section("marmot_rtroots")))
#define RT_NOTPTR __attribute__((section("marmot_rtnoptr")))
#define RT_DATA __attribute__((section("marmot_rtdata")))
typedef unsigned long uintptr_t;
struct node { struct node *next; int v; };

static unsigned long long bad_counter;     // unmarked (no pointer)
static struct node *bad_ptr;               // unmarked (pointer)
static uintptr_t bad_addr;                 // unmarked (pointer-sized integer)
RT_DATA static struct node bad_data_node;  // RT_DATA with a pointer in a member
RT_DATA static uintptr_t bad_data_addr[4]; // RT_DATA with pointer-sized integers
RT_ROOT static int bad_root_int;           // RT_ROOT on no pointer

RT_DATA static unsigned long long ok_counter;
RT_ROOT static struct node *ok_root;
RT_NOTPTR static uintptr_t ok_size;
RT_DATA static void (*ok_fn)(void);        // function pointers are table indices
static const int ok_table[2] = {1, 2};     // read-only

int use(int i) {
  RT_DATA static int ok_local;
  static void *bad_local;                  // unmarked (pointer)
  ok_local += i;
  bad_local = &ok_local;
  bad_counter += i;
  bad_addr += (uintptr_t)bad_ptr + (uintptr_t)bad_local;
  bad_data_addr[i & 3] = (uintptr_t)bad_data_node.next;
  if (ok_fn) ok_fn();
  return ok_table[i & 1] + bad_root_int + (int)ok_counter + (ok_root != 0) + (int)ok_size;
}
