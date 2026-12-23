import unittest

if __package__:
    from .run import bare_tool
else:
    from run import bare_tool


class BareToolTest(unittest.TestCase):
    def test_arguments(self):
        for cmd in (
            "echo 'a|not b'",
            'echo "x;FileCheck y"',
            "printf '%s' '|' not",
            r"echo a\|not b",
            "echo 'x && not y' | %FileCheck %s",
            "env -u NAME %not %backend | %FileCheck %s",
            "env -u FileCheck echo not",
            "echo not 2>&1 # | FileCheck",
            "echo 'unterminated",
        ):
            with self.subTest(cmd=cmd):
                self.assertIsNone(bare_tool(cmd))

    def test_commands(self):
        for cmd, want in (
            ("env -u NAME FileCheck %s", "FileCheck"),
            ("env -i -u A -u B X='a b' not %backend", "not"),
            ("echo x|FileCheck %s", "FileCheck"),
            ("echo 'x;not y' && env --unset=NAME -- FileCheck", "FileCheck"),
            ("(A=1 not %backend)", "not"),
            ("echo x 2>&1 || env A=b not %backend", "not"),
        ):
            with self.subTest(cmd=cmd):
                self.assertEqual(bare_tool(cmd), want)


if __name__ == "__main__":
    unittest.main()
