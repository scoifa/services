# Compare options for a starter notebook

Sources checked December 18, 2026 in India. Compare a generated CSV summary
and a simple CPU-only regression. Both tasks use 1,000 rows and the Python
standard library. Start on CPU with enough memory to load the two columns.
GPU availability is a separate provider choice.

| Option | Account and connection | Sessions and export | CPU and memory considerations |
| --- | --- | --- | --- |
| Personal machine | A local Python installation. The example runs offline once Python is available. | Keep the CSV and code on disk alongside the notebook, if using one. Use `.ipynb` for a notebook and CSV for data. | The machine's available memory and installed packages determine the ceiling. Start here for the example or a course environment already set up. |
| Colab free | A Google account for personal saved notebooks and an internet connection for the hosted runtime. | Colab notebooks can be saved in Drive and downloaded as `.ipynb`. Download generated data separately. Hosted runtimes have a finite lifetime. | Useful when a browser is available and local installation is difficult. Idle limits, available memory and hardware can vary. Start with the CPU runtime. |
| Kaggle Notebooks | A Kaggle account to create and run a notebook. The web interface needs internet access. Outbound access from the notebook is a separate session setting. | Save a version to retain an execution and its outputs. Download the `.ipynb` and any required output files. | Useful when a repeatable hosted run with saved outputs is helpful. Session resources vary with the selected environment. Start with the CPU setting. |

[Colab FAQ](https://research.google.com/colaboratory/faq.html) ·
[Kaggle Notebooks](https://www.kaggle.com/docs/notebooks) ·
[Kaggle notebook export and GPU guidance](https://www.kaggle.com/docs/efficient-gpu-usage).

Colab describes changing limits on accelerators, idle time and runtime
duration. Kaggle documents CPU and accelerator settings and GPU-use
monitoring. Check availability in the provider's UI before planning an
accelerated task. Neither example needs an accelerator, and the local
test provides no measurements of hosted capacity.

## Run both examples locally

```python
import csv
from pathlib import Path
from statistics import mean
from tempfile import TemporaryDirectory

with TemporaryDirectory() as directory:
    path = Path(directory) / "synthetic.csv"
    with path.open("w", newline="") as stream:
        writer = csv.writer(stream)
        writer.writerow(("x", "y"))
        writer.writerows((x, 2 * x + 3) for x in range(1, 1001))

    with path.open(newline="") as stream:
        rows = list(csv.DictReader(stream))
    x = [float(row["x"]) for row in rows]
    y = [float(row["y"]) for row in rows]
    mean_x, mean_y = mean(x), mean(y)
    print(f"rows={len(rows)}, mean_y={mean_y:.1f}")

    slope = sum((a - mean_x) * (b - mean_y) for a, b in zip(x, y))
    slope /= sum((a - mean_x) ** 2 for a in x)
    intercept = mean_y - slope * mean_x
    print(f"slope={slope:.1f}, intercept={intercept:.1f}")
```

On x86-64 Linux with Python 3.14.10 and networking disabled, the example
printed `rows=1000, mean_y=1004.0` and `slope=2.0, intercept=3.0`.
The temporary CSV was removed at the end of the run.

Use the [pilot checklist](pilot-readiness.md) if repeated setup failures,
unavailable packages or measured resource needs still prevent students
from finishing a concrete assignment.
