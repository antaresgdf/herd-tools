// Open documents of the daemon: one per path whatever the number of clients,
// with reference counts per client and versions owned by the daemon.
import { pathToUri } from './normalize.mjs';

export class DocumentStore {
  constructor() {
    /** @type {Map<string, {path, uri, languageId, text, version, server, refs: Map<string, number>}>} */
    this.docs = new Map();
  }

  get(filePath) {
    return this.docs.get(filePath) ?? null;
  }

  /**
   * Opens `filePath` for `clientId` in `server`. A document that is already
   * open only gains a reference; different text counts as a change.
   */
  open(clientId, { path: filePath, languageId, text }, server) {
    let doc = this.docs.get(filePath);
    if (doc) {
      doc.refs.set(clientId, (doc.refs.get(clientId) ?? 0) + 1);
      if (doc.text !== text) this.change(filePath, text);
      return doc;
    }
    doc = { path: filePath, uri: pathToUri(filePath), languageId, text, version: 1, server, refs: new Map([[clientId, 1]]) };
    this.docs.set(filePath, doc);
    server.openDocument(doc);
    return doc;
  }

  /** Full-text change from any client; returns false for a document that is not open. */
  change(filePath, text) {
    const doc = this.docs.get(filePath);
    if (!doc) return false;
    doc.text = text;
    doc.version++;
    doc.server.changeDocument(doc);
    return true;
  }

  save(filePath, text) {
    const doc = this.docs.get(filePath);
    if (!doc) return false;
    if (text !== undefined && text !== doc.text) this.change(filePath, text);
    doc.server.saveDocument(doc);
    return true;
  }

  /** Drops one reference of `clientId`; the last reference closes the document. */
  close(clientId, filePath) {
    const doc = this.docs.get(filePath);
    const count = doc?.refs.get(clientId);
    if (!count) return false;
    if (count > 1) doc.refs.set(clientId, count - 1);
    else doc.refs.delete(clientId);
    if (doc.refs.size === 0) this.#remove(doc);
    return true;
  }

  /** Drops every reference of a client that went away. */
  releaseClient(clientId) {
    for (const doc of [...this.docs.values()]) {
      if (!doc.refs.delete(clientId)) continue;
      if (doc.refs.size === 0) this.#remove(doc);
    }
  }

  #remove(doc) {
    this.docs.delete(doc.path);
    doc.server.closeDocument(doc);
  }
}
