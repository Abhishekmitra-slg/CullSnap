// Fills in what the oldest web view CullSnap runs in lacks. macOS 12 shipped
// Safari 15.0, and Object.hasOwn, which the component library calls, came with
// 15.4. The build target only rewrites syntax, never missing functions.

export interface HasOwnHolder {
    hasOwn?: (object: object, key: PropertyKey) => boolean;
}

export function addHasOwn(holder: HasOwnHolder): void {
    if (holder.hasOwn) return;
    Object.defineProperty(holder, 'hasOwn', {
        value: (object: object, key: PropertyKey): boolean => Object.prototype.hasOwnProperty.call(object, key),
        configurable: true,
        writable: true,
    });
}

addHasOwn(Object);
