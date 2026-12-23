import * as fs from "fs";

export function makeExecutable(filePath: string): void {
  fs.writeFileSync(filePath, "#!/bin/sh\nexit 0\n");
  fs.chmodSync(filePath, 0o755);
}
