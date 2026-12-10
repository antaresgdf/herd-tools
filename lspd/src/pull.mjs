// Pull diagnostics (`textDocument/diagnostic`) for servers that only offer
// them that way, like TypeScript 7. The daemon pulls after open and change and
// publishes the reports like pushed ones, so clients see one diagnostics stream.
import { CancellationTokenSource, LSPErrorCodes, ResponseError } from 'vscode-languageserver-protocol/node';

export class DiagnosticPuller {
  /**
   * @param {object} options
   * @param {import('vscode-languageserver-protocol/node').MessageConnection} options.connection
   * @param {{interFileDependencies?: boolean, identifier?: string}} options.provider server's diagnosticProvider
   * @param {Map<string, {path, uri, version}>} options.documents open documents of the server
   * @param {(doc: {path, uri}, diagnostics: object[]) => void} options.publish raw LSP diagnostics of a document
   */
  constructor({ connection, provider, documents, publish, log, label, delayMs }) {
    this.connection = connection;
    this.provider = provider;
    this.documents = documents;
    this.publish = publish;
    this.log = log;
    this.label = label;
    this.delayMs = delayMs;
    this.dirty = new Set();
    this.timer = null;
    /** @type {Map<string, CancellationTokenSource>} */
    this.inFlight = new Map();
    this.resultIds = new Map();
  }

  /** A document opened or changed; with inter-file dependencies every open document is pulled again. */
  schedule(doc) {
    if (this.provider.interFileDependencies) for (const p of this.documents.keys()) this.dirty.add(p);
    else this.dirty.add(doc.path);
    this.#arm();
  }

  /** `workspace/diagnostic/refresh`: pull every open document again. */
  refresh() {
    for (const p of this.documents.keys()) this.dirty.add(p);
    this.#arm();
  }

  /** A closed document: nobody pulls it any more, so its diagnostics go. */
  forget(doc) {
    this.dirty.delete(doc.path);
    this.inFlight.get(doc.path)?.cancel();
    this.inFlight.delete(doc.path);
    this.resultIds.delete(doc.path);
    this.publish(doc, []);
  }

  dispose() {
    clearTimeout(this.timer);
    for (const cts of this.inFlight.values()) cts.cancel();
    this.inFlight.clear();
    this.dirty.clear();
  }

  #arm() {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => this.#flush(), this.delayMs);
  }

  #flush() {
    const paths = [...this.dirty];
    this.dirty.clear();
    for (const p of paths) {
      const doc = this.documents.get(p);
      if (doc) this.#pull(doc);
    }
  }

  async #pull(doc) {
    this.inFlight.get(doc.path)?.cancel();
    const cts = new CancellationTokenSource();
    this.inFlight.set(doc.path, cts);
    const params = { textDocument: { uri: doc.uri } };
    if (this.provider.identifier) params.identifier = this.provider.identifier;
    const previousResultId = this.resultIds.get(doc.path);
    if (previousResultId) params.previousResultId = previousResultId;
    try {
      const report = await this.connection.sendRequest('textDocument/diagnostic', params, cts.token);
      if (cts.token.isCancellationRequested || this.documents.get(doc.path) !== doc) return;
      if (report.resultId) this.resultIds.set(doc.path, report.resultId);
      if (report.kind === 'full') this.publish(doc, report.items);
    } catch (err) {
      if (cts.token.isCancellationRequested) return;
      if (err instanceof ResponseError && err.code === LSPErrorCodes.ServerCancelled && err.data?.retriggerRequest === true) {
        this.dirty.add(doc.path);
        this.#arm();
        return;
      }
      if (err instanceof ResponseError && err.code === LSPErrorCodes.ContentModified) return;
      this.log.warn(`${this.label}: textDocument/diagnostic failed:`, err.message);
    } finally {
      if (this.inFlight.get(doc.path) === cts) this.inFlight.delete(doc.path);
      cts.dispose();
    }
  }
}
