import Tesseract from '@/components/Tesseract';

export const metadata = {
  title: 'Legion tesseract · live sandbox fabric',
  description:
    'A four-dimensional tesseract whose faces are the four Legion sandboxes, driven by real crossing events from the epoch-ordered bus and by join state the safety kernel owns.',
};

export default function TesseractPage() {
  return (
    <main className="shell">
      <p className="eyebrow">Legion fabric · live bus · page 05</p>
      <h1 className="hero-title">
        Four sandboxes. <em>One shared bus.</em>
      </h1>
      <p className="lede">
        Trinity, Inference, COS-QVM and Memory are the four faces of the tesseract. A gray edge is the shared
        state bus. A dot travels an edge only when a real message crosses between two sandboxes that the safety
        kernel has joined — the pulse is the event, not an animation. Fuse and split come from the kernel&apos;s
        join record, and no sandbox can move it.
      </p>

      <div className="statrow">
        <div className="stat">
          <b>4 faces</b>
          <span>Trinity · Inference · COS-QVM · Memory</span>
        </div>
        <div className="stat">
          <b>epoch ordered</b>
          <span>out-of-order events dropped</span>
        </div>
        <div className="stat">
          <b>0</b>
          <span>sandboxes with join authority</span>
        </div>
        <div className="stat">
          <b>1 socket</b>
          <span>snapshot on connect</span>
        </div>
      </div>

      <Tesseract />

      <section className="panel" style={{ marginTop: 16 }}>
        <div className="panel-head">
          <h2 className="panel-title">what is wired, and what is not</h2>
          <span className="tag">honest status</span>
        </div>
        <div className="stack">
          <div className="stack-row">
            <div className="stack-layer">
              events
              <small>running</small>
            </div>
            <p className="stack-fn">
              Every crossing publishes a typed event to the runtime bus with source, target, event type, epoch,
              timestamp and the SHA-256 of the payload. The payload never crosses the bus, and the same event is
              streamed to every connected client over <code>/ws/legion</code>.
            </p>
          </div>
          <div className="stack-row">
            <div className="stack-layer">
              join record
              <small>running</small>
            </div>
            <p className="stack-fn">
              The kernel evaluates the constitution on every join or split, signs the ruling with HMAC-SHA256 and
              binds it to the current epoch. A model, an agent or a sandbox channel is refused without a human
              approval on record; a forged or stale decision cannot move the record.
            </p>
          </div>
          <div className="stack-row">
            <div className="stack-layer">
              this renderer
              <small>running</small>
            </div>
            <p className="stack-fn">
              Sixteen vertices, thirty-two edges, four faces, drawn as SVG with a real 4D projection: two 4D
              rotations, perspective, then 2D. Drag to rotate. Dots are placed by interpolating the route in four
              dimensions before projecting, so a diagonal crossing bends through the intermediate face it actually
              traverses.
            </p>
          </div>
          <div className="stack-row">
            <div className="stack-layer">
              runtime process
              <small>separate</small>
            </div>
            <p className="stack-fn">
              The sandboxes and the kernel run in the Python runtime, not inside this Next.js app.{' '}
              <code>python -m legion_runtime</code> serves the socket on <code>127.0.0.1:8000</code>. If it is not
              running, this page shows a disconnected state and retries with backoff; it will not invent traffic.
              Point <code>NEXT_PUBLIC_LEGION_WS_URL</code> at another host if you move it.
            </p>
          </div>
        </div>
        <p className="check-foot">
          The Go orchestrator in <code>src/</code> still owns the request path it owned before. This runtime is an
          additive fabric for the four sandboxes and does not replace it, and nothing in it grants a model
          execution authority.
        </p>
      </section>
    </main>
  );
}
