"""M0-11B: kernel counter evidence must preserve names and reject incomplete input."""
import importlib.util
import argparse
from pathlib import Path
import unittest

SPEC = importlib.util.spec_from_file_location("bench_sampling", Path(__file__).parents[2] / "bench/sample-host.py")
SAMPLING = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(SAMPLING)
BENCH_SPEC = importlib.util.spec_from_file_location("bench_cli", Path(__file__).parents[2] / "bench/bench.py")
BENCH = importlib.util.module_from_spec(BENCH_SPEC)
BENCH_SPEC.loader.exec_module(BENCH)


class BenchSamplingTests(unittest.TestCase):
    def test_m011b_formal_command_stays_exact_and_latency_is_separate(self):
        args = argparse.Namespace(action="run-baseline", scenario="js", wrk=Path("/tmp/wrk"),
                                  target="http://192.0.2.2/", aux_latency=False)
        _, commands = BENCH.wrk_commands(args)
        self.assertEqual(commands[1], ("measure", ["/tmp/wrk", "-t8", "-c5000", "-d30s",
                                                  "--timeout", "10s", "http://192.0.2.2/"]))
        args.aux_latency = True
        _, diagnostic = BENCH.wrk_commands(args)
        self.assertEqual(diagnostic[1][1][:-3], commands[1][1][:-1])
        self.assertEqual(diagnostic[1][1][-3:], ["-s", str(BENCH.HERE / "latency.lua"), args.target])

    def test_m011b_named_queue_counters_follow_kernel_header(self):
        text = "TcpExt: ListenDrops Other ListenOverflows\nTcpExt: 7 900 3\nTcp: RetransSegs\nTcp: 8\n"
        self.assertEqual(SAMPLING.named_counters(text)["TcpExt"],
                         {"ListenDrops": 7, "Other": 900, "ListenOverflows": 3})

    def test_m011b_incomplete_or_mismatched_counters_are_not_zero(self):
        for text in ["TcpExt: ListenDrops\n", "TcpExt: A B\nTcpExt: 1\n", "TcpExt: A\nTcp: 1\n"]:
            with self.subTest(text=text), self.assertRaises(ValueError):
                SAMPLING.named_counters(text)

    def test_m011b_network_direction_and_missing_interface(self):
        text = "header\nheader\n lo: " + " ".join(["0"] * 16) + "\n eth0: " + " ".join(map(str, range(16))) + "\n"
        self.assertEqual(SAMPLING.network_counters(text, "eth0"),
                         {"rx_bytes": 0, "rx_packets": 1, "rx_errors": 2, "rx_drops": 3,
                          "tx_bytes": 8, "tx_packets": 9, "tx_errors": 10, "tx_drops": 11})
        with self.assertRaises(ValueError):
            SAMPLING.network_counters(text, "eth1")


if __name__ == "__main__":
    unittest.main()
