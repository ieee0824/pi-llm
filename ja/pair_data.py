from pathlib import Path
import json,struct,sys
data=json.loads(Path("build/hundred/dataset.json").read_text())
# Rows 0:64 selected checkpoints; 64:72 provided FP32 fixtures. Exclude both.
for r in data[128:256]:
    sys.stdout.buffer.write(struct.pack('<64H',*r[:64]))
