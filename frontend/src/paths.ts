// A drive letter (C:\) or a network share (\\server) marks a Windows path.
const WINDOWS_PATH = /^([a-zA-Z]:|\\\\)/;

// baseName returns the last part of a file or folder path that the app gave. A
// backslash only separates parts of a Windows path: on macOS and Linux it can be
// part of a file's name.
export function baseName(path: string): string {
    const separator = WINDOWS_PATH.test(path) ? /[\\/]/ : '/';
    return path.split(separator).filter(Boolean).pop() ?? path;
}

// parentPath returns the folder that a file or folder path of the app is in.
export function parentPath(path: string): string {
    return path.slice(0, -(baseName(path).length + 1));
}
