"""Log PitPat-T01 treadmill metrics to CSV. Usage: python tools/pitpat_log.py [out.csv] [seconds]
Needs: pip install bleak. Field offsets are inferred, not documented: verify vs the display."""
import asyncio, csv, sys, time
from bleak import BleakClient

ADDR = "7C:FE:62:A5:74:57"
CHAR = "0000fba2-0000-1000-8000-00805f9b34fb"
out = sys.argv[1] if len(sys.argv) > 1 else "pitpat.csv"
secs = float(sys.argv[2]) if len(sys.argv) > 2 else 0  # 0 = until Ctrl-C

async def main():
    with open(out, "w", newline="") as f:
        w = csv.writer(f)
        w.writerow(["time", "speed_kmh", "target_kmh", "distance_m", "elapsed_s", "unk19", "raw"])
        def on(_, d):
            if len(d) < 24 or d[0] != 0x66: return
            row = [time.strftime("%H:%M:%S"), int.from_bytes(d[3:5], "big") / 1000,
                   int.from_bytes(d[5:7], "big") / 1000, int.from_bytes(d[7:11], "big"),
                   int.from_bytes(d[20:24], "big") / 1000, d[19], d.hex()]
            w.writerow(row); f.flush(); print(*row[:6])
        async with BleakClient(ADDR, timeout=20) as c:
            await c.start_notify(CHAR, on)
            await (asyncio.sleep(secs) if secs else asyncio.Event().wait())

try: asyncio.run(main())
except KeyboardInterrupt: pass
