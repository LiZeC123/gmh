import pathlib
import re
import subprocess

readme = pathlib.Path("README.md")
help_text = subprocess.run(["./gmh", "-h"], check=False, capture_output=True, text=True).stdout.rstrip()
src = readme.read_text()
new = re.sub(
    r"(<!-- BEGIN USAGE -->\n).*?(\n<!-- END USAGE -->)",
    lambda m: f"{m.group(1)}```text\n{help_text}\n```{m.group(2)}",
    src, flags=re.DOTALL,
)
if new != src:
    readme.write_text(new)
    print("README.md updated")