import { createRoot } from "react-dom/client";
import { useEffect, useRef, useState } from "react";
// oxlint-disable-next-line import/no-unassigned-import -- a stylesheet is imported for its side effect
import "./styles.css";
import { History, loadComments, loadVersions, type Comment } from "./lib";
import { Feed } from "./Feed";
import { CommentMode } from "./CommentMode";
import { Compare } from "./Compare";

// One page. No hash: every version. #v3: comment mode on v3. #v3/vs/v1: v3 side by side with v1.
function App() {
  const [data, setData] = useState<{ project: string; h: History }>();
  const [comments, setComments] = useState<Comment[]>([]);
  const [error, setError] = useState("");
  // Carry the playhead across a C press once, without replaying it on back/forward.
  const pending = useRef<{ hash: string; at: number } | undefined>(undefined);
  const [{ hash, at }, setRoute] = useState<{ hash: string; at?: number }>({ hash: location.hash });
  const openComment = (version: string, time: number) => {
    pending.current = { hash: `#${version}`, at: time };
    location.hash = pending.current.hash;
  };

  useEffect(() => {
    const onHash = () => {
      const next = pending.current;
      pending.current = undefined;
      setRoute(next?.hash === location.hash ? next : { hash: location.hash });
    };
    addEventListener("hashchange", onHash);
    const load = async () => {
      const [v, c] = await Promise.all([loadVersions(), loadComments()]);
      setData({ project: v.project, h: new History(v.versions) });
      setComments(c);
    };
    load().catch((e: Error) => setError(e.message));
    return () => removeEventListener("hashchange", onHash);
  }, []);

  if (error)
    return (
      <main className="wrap">
        <h1>Couldn&apos;t load the versions</h1>
        <p className="muted">{error}</p>
      </main>
    );
  if (!data) return null;
  const { project, h } = data;
  if (h.versions.length === 0)
    return (
      <main className="wrap">
        <h1>No versions yet</h1>
        <p className="muted">
          Save one with <code>v2 save</code>, then refresh this page.
        </p>
      </main>
    );

  const [ver = "", , base = ""] = hash.replace(/^#\/?/u, "").split("/");
  const V = h.byId[ver];
  const B = h.byId[base];
  const refresh = () => loadComments().then(setComments);
  if (V && B?.video && h.num(base) < h.num(ver))
    return <Compare openComment={openComment} key={hash} project={project} h={h} A={V} B={B} />;
  if (V) return <CommentMode commentAt={at} key={ver} project={project} V={V} comments={comments} refresh={refresh} />;
  return <Feed openComment={openComment} project={project} h={h} comments={comments} />;
}

const root = document.querySelector("#root");
if (root) createRoot(root).render(<App />);
