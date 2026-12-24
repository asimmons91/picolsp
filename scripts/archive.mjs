// Minimal cross-platform ZIP and .tar.gz reader/extractor used by packaging
// scripts so Windows does not depend on external unzip/tar binaries.
import * as fs from "node:fs";
import * as path from "node:path";
import * as zlib from "node:zlib";

const CRC_TABLE = new Uint32Array(256);
for (let n = 0; n < 256; n++) {
  let c = n;
  for (let k = 0; k < 8; k++) {
    c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  }
  CRC_TABLE[n] = c >>> 0;
}

export function crc32(data) {
  let crc = 0xffffffff;
  for (let i = 0; i < data.length; i++) {
    crc = CRC_TABLE[(crc ^ data[i]) & 0xff] ^ (crc >>> 8);
  }
  return (crc ^ 0xffffffff) >>> 0;
}

function readCString(buffer, start, end) {
  const slice = buffer.subarray(start, end);
  const nul = slice.indexOf(0);
  return slice.subarray(0, nul === -1 ? slice.length : nul).toString("utf8");
}

export function readZipEntries(filePath) {
  const data = fs.readFileSync(filePath);
  let eocd = -1;
  const minOffset = Math.max(0, data.length - 22 - 0xffff);
  for (let i = data.length - 22; i >= minOffset; i--) {
    if (data.readUInt32LE(i) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd < 0) {
    throw new Error(`not a ZIP archive: ${filePath}`);
  }
  const entryCount = data.readUInt16LE(eocd + 10);
  const directorySize = data.readUInt32LE(eocd + 12);
  const directoryOffset = data.readUInt32LE(eocd + 16);
  if (
    entryCount === 0xffff ||
    directorySize === 0xffffffff ||
    directoryOffset === 0xffffffff
  ) {
    throw new Error(`ZIP64 archives are not supported: ${filePath}`);
  }
  if (directoryOffset + directorySize > data.length) {
    throw new Error(`corrupt ZIP central directory: ${filePath}`);
  }
  const entries = [];
  let offset = directoryOffset;
  for (let index = 0; index < entryCount; index++) {
    if (offset + 46 > data.length || data.readUInt32LE(offset) !== 0x02014b50) {
      throw new Error(`corrupt ZIP central directory entry in ${filePath}`);
    }
    const versionMadeBy = data.readUInt16LE(offset + 4);
    const flags = data.readUInt16LE(offset + 8);
    const method = data.readUInt16LE(offset + 10);
    const expectedCrc = data.readUInt32LE(offset + 16);
    const compressedSize = data.readUInt32LE(offset + 20);
    const uncompressedSize = data.readUInt32LE(offset + 24);
    const nameLength = data.readUInt16LE(offset + 28);
    const extraLength = data.readUInt16LE(offset + 30);
    const commentLength = data.readUInt16LE(offset + 32);
    const externalAttributes = data.readUInt32LE(offset + 38);
    const localOffset = data.readUInt32LE(offset + 42);
    if (flags & 0x1) {
      throw new Error(`encrypted ZIP entries are not supported: ${filePath}`);
    }
    const name = data
      .subarray(offset + 46, offset + 46 + nameLength)
      .toString("utf8");
    offset += 46 + nameLength + extraLength + commentLength;
    if (
      localOffset + 30 > data.length ||
      data.readUInt32LE(localOffset) !== 0x04034b50
    ) {
      throw new Error(`corrupt ZIP local header for ${name} in ${filePath}`);
    }
    const localNameLength = data.readUInt16LE(localOffset + 26);
    const localExtraLength = data.readUInt16LE(localOffset + 28);
    const compressedStart = localOffset + 30 + localNameLength + localExtraLength;
    const compressedEnd = compressedStart + compressedSize;
    if (compressedEnd > data.length) {
      throw new Error(`truncated ZIP entry ${name} in ${filePath}`);
    }
    const compressed = data.subarray(compressedStart, compressedEnd);
    let contents;
    if (method === 0) {
      contents = Buffer.from(compressed);
    } else if (method === 8) {
      contents = zlib.inflateRawSync(compressed);
    } else {
      throw new Error(`unsupported ZIP compression method ${method} for ${name}`);
    }
    if (contents.length !== uncompressedSize) {
      throw new Error(`ZIP size mismatch for ${name} in ${filePath}`);
    }
    if (crc32(contents) !== expectedCrc) {
      throw new Error(`ZIP CRC mismatch for ${name} in ${filePath}`);
    }
    const hostSystem = versionMadeBy >>> 8;
    const unixMode = hostSystem === 3 || externalAttributes !== 0 ? (externalAttributes >>> 16) & 0xffff : 0;
    const isDirectory = name.endsWith("/") || (unixMode & 0o170000) === 0o040000;
    entries.push({
      name: name.replace(/^\.\//, ""),
      data: contents,
      mode: unixMode,
      isDirectory,
    });
  }
  return entries;
}

function parsePaxRecords(data) {
  const records = {};
  let offset = 0;
  while (offset < data.length) {
    const space = data.indexOf(0x20, offset);
    if (space < 0) {
      break;
    }
    const lengthText = data.subarray(offset, space).toString("ascii");
    const recordLength = Number.parseInt(lengthText, 10);
    if (!Number.isFinite(recordLength) || recordLength <= 0) {
      break;
    }
    const record = data
      .subarray(space + 1, offset + recordLength)
      .toString("utf8")
      .replace(/\n$/, "");
    const equals = record.indexOf("=");
    if (equals > 0) {
      records[record.slice(0, equals)] = record.slice(equals + 1);
    }
    offset += recordLength;
  }
  return records;
}

export function readTarGzEntries(filePath) {
  const compressed = fs.readFileSync(filePath);
  let archive;
  try {
    archive = zlib.gunzipSync(compressed);
  } catch (err) {
    throw new Error(`invalid gzip archive ${filePath}: ${err instanceof Error ? err.message : String(err)}`);
  }
  const entries = [];
  let offset = 0;
  let pendingLongName;
  let pendingPax = {};
  const zeros = Buffer.alloc(512);
  while (offset + 512 <= archive.length) {
    const header = archive.subarray(offset, offset + 512);
    if (header.equals(zeros)) {
      break;
    }
    const rawName = readCString(header, 0, 100);
    const modeText = readCString(header, 100, 108).trim();
    const sizeText = readCString(header, 124, 136).trim();
    const checksumText = readCString(header, 148, 156).trim();
    const typeFlag = String.fromCharCode(header[156] || 0x30);
    const magic = readCString(header, 257, 263);
    const prefix = magic.startsWith("ustar") ? readCString(header, 345, 500) : "";
    if (!/^[0-7]+$/.test(checksumText)) {
      throw new Error(`corrupt tar header checksum in ${filePath}`);
    }
    const expectedChecksum = Number.parseInt(checksumText, 8);
    let sum = 0;
    for (let i = 0; i < 512; i++) {
      sum += i >= 148 && i < 156 ? 0x20 : header[i];
    }
    if (sum !== expectedChecksum) {
      throw new Error(`corrupt tar header checksum in ${filePath}`);
    }
    let size = Number.parseInt(sizeText || "0", 8);
    if (!Number.isFinite(size) || size < 0) {
      throw new Error(`corrupt tar entry size in ${filePath}`);
    }
    const dataStart = offset + 512;
    const nextOffset = dataStart + Math.ceil(size / 512) * 512;
    if (dataStart + size > archive.length) {
      throw new Error(`truncated tar archive ${filePath}`);
    }
    let data = archive.subarray(dataStart, dataStart + size);
    offset = nextOffset;

    if (typeFlag === "L") {
      pendingLongName = data.toString("utf8").replace(/\0+$/, "");
      continue;
    }
    if (typeFlag === "x") {
      pendingPax = { ...pendingPax, ...parsePaxRecords(data) };
      continue;
    }
    if (typeFlag === "g") {
      continue;
    }
    if (pendingPax.size !== undefined) {
      // PAX size overrides the header size for this entry.
      const paxSize = Number.parseInt(pendingPax.size, 10);
      if (Number.isFinite(paxSize) && paxSize >= 0 && paxSize !== size) {
        const paxDataStart = dataStart;
        const paxNextOffset = paxDataStart + Math.ceil(paxSize / 512) * 512;
        if (paxDataStart + paxSize > archive.length) {
          throw new Error(`truncated tar archive ${filePath}`);
        }
        data = archive.subarray(paxDataStart, paxDataStart + paxSize);
        offset = paxNextOffset;
      }
    }
    let name = pendingPax.path ?? pendingLongName ?? (prefix ? `${prefix}/${rawName}` : rawName);
    pendingLongName = undefined;
    pendingPax = {};
    if (name === "") {
      continue;
    }
    if (typeFlag === "0" || typeFlag === "\0" || typeFlag === "5") {
      const mode = Number.parseInt(modeText || "0", 8);
      entries.push({
        name: name.replace(/^\.\//, ""),
        data: Buffer.from(data),
        mode: Number.isFinite(mode) ? mode & 0o7777 : 0,
        isDirectory: typeFlag === "5" || name.endsWith("/"),
      });
    }
  }
  return entries;
}

export function readArchiveEntries(archivePath, ext) {
  if (ext === ".zip") {
    return readZipEntries(archivePath);
  }
  if (ext === ".tar.gz" || ext === ".tgz") {
    return readTarGzEntries(archivePath);
  }
  throw new Error(`unsupported archive type ${ext}: ${archivePath}`);
}

export function extractArchive(archivePath, destination, ext) {
  const entries = readArchiveEntries(archivePath, ext);
  const root = path.resolve(destination);
  fs.mkdirSync(root, { recursive: true });
  for (const entry of entries) {
    const normalized = entry.name.replace(/\\/g, "/").replace(/^\.?\//, "");
    if (normalized === "") {
      continue;
    }
    const target = path.resolve(root, normalized);
    if (target !== root && !target.startsWith(root + path.sep)) {
      throw new Error(`archive entry escapes destination: ${entry.name}`);
    }
    if (entry.isDirectory) {
      fs.mkdirSync(target, { recursive: true });
      continue;
    }
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(target, entry.data);
    if (entry.mode && process.platform !== "win32") {
      try {
        fs.chmodSync(target, entry.mode & 0o777);
      } catch {
        // Preserve contents even if the host cannot set the archived mode.
      }
    }
  }
  return entries;
}
