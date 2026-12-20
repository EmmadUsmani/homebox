import { thisHost } from "../platform";
import { type FormEvent, type ReactNode, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Call } from "@wailsio/runtime";
import type { CreateOptions, CreationImage, Defaults, LifecycleController } from "./useLifecycle";
import "./lifecycle.css";

function Dialog({ title, close, children }: { title: string; close: () => void; children: ReactNode }) {
    const dialog = useRef<HTMLDialogElement>(null);
    useLayoutEffect(() => {
        const element = dialog.current;
        element?.showModal();
        return () => element?.close();
    }, []);
    return <dialog className="lifecycle-dialog" aria-label={title} ref={dialog}
        onCancel={(event) => { event.preventDefault(); close(); }}>
        <h1>{title}</h1>
        {children}
    </dialog>;
}

export function CreateVM({ create, close }: {
    create: (options: CreateOptions) => void;
    close: () => void;
}) {
    const [defaults, setDefaults] = useState<Defaults>();
    const [error, setError] = useState("");
    const [images, setImages] = useState<CreationImage[]>();
    const [imageError, setImageError] = useState("");
    const [source, setSource] = useState("default");
    const [profile, setProfile] = useState("");
    const image = images?.find(({ Name }) => source === `image:${Name}`);
    const effectiveProfile = image?.Profile ?? (profile || defaults?.Profile);
    useEffect(() => {
        let active = true;
        Call.ByName("main.Lifecycle.Defaults").then(
            (value: Defaults) => { if (active) setDefaults(value); },
            (failure) => { if (active) setError(String(failure)); },
        );
        Call.ByName("main.Lifecycle.Images").then(
            (value: CreationImage[]) => { if (active) setImages(value); },
            (failure) => { if (active) setImageError(String(failure)); },
        );
        return () => { active = false; };
    }, []);

    function submit(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        if (!defaults || !effectiveProfile) return;
        const form = new FormData(event.currentTarget);
        const Name = String(form.get("name"));
        const size = (key: "CPUs" | "MemoryGiB" | "DiskGiB") => {
            const entered = Number(form.get(key));
            const defaultSize = key === "DiskGiB" && image ? image.DiskGiB : defaults[key];
            return entered === defaultSize ? 0 : entered;
        };
        create({
            Name, Profile: effectiveProfile, CPUs: size("CPUs"),
            MemoryGiB: size("MemoryGiB"), DiskGiB: size("DiskGiB"),
            Image: image?.Name ?? "", ForceProvision: source === "fresh",
            NestedVirt: form.has("nested-virt"),
        });
    }

    return <Dialog title="New VM" close={close}>
        {error && <p className="notice" role="alert">{error}</p>}
        <form className="lifecycle-form" onSubmit={submit}>
            <label>VM name<input id="new-vm-name" name="name" required autoFocus /></label>
            <p className="muted">Use 1–31 lowercase letters, digits or hyphens, starting with a letter.</p>
            {defaults ? <>
                <label>Boot source<select name="source" value={source} onChange={(event) => setSource(event.currentTarget.value)}>
                    <option value="default">Profile default</option>
                    <option value="fresh">Provision from scratch</option>
                    {!!images?.length && <optgroup label="Saved images">
                        {images.map(({ Name, Profile }) => <option key={Name} value={`image:${Name}`}>{Name} ({Profile})</option>)}
                    </optgroup>}
                </select></label>
                {!images && (imageError
                    ? <p className="notice" role="status">Saved images unavailable. {imageError}</p>
                    : <p className="muted" role="status">Loading saved images…</p>)}
                {image && <p className="muted">This copies the image disk, including any credentials stored on it.</p>}
                <label>Profile<select name="profile" value={effectiveProfile} disabled={!!image}
                    onChange={(event) => setProfile(event.currentTarget.value)}>
                    {defaults.Profiles.map((profile) => <option key={profile}>{profile}</option>)}
                </select></label>
                <div className="lifecycle-sizes">
                    {([["CPUs", "CPUs"], ["MemoryGiB", "Memory (GiB)"], ["DiskGiB", "Disk (GiB)"]] as const).map(([key, label]) =>
                        <label key={key === "DiskGiB" ? image?.Name ?? key : key}>{label}
                            <input type="number" id={`new-vm-${key}`} name={key}
                                min={key === "DiskGiB" ? image?.DiskGiB ?? 1 : 1}
                                required defaultValue={key === "DiskGiB" ? image?.DiskGiB ?? defaults[key] : defaults[key]} />
                        </label>)}
                </div>
                {defaults.CanNest && effectiveProfile === "ubuntu" && <label className="lifecycle-checkbox">
                    <input type="checkbox" name="nested-virt" /> Enable nested virtualization
                </label>}
            </> : !error && <p role="status">Loading VM defaults…</p>}
            <div className="lifecycle-buttons">
                <button type="button" onClick={close}>Cancel</button>
                <button type="submit" className="primary" disabled={!defaults}>Create VM</button>
            </div>
        </form>
    </Dialog>;
}

export function VMActions({ name, busy, lifecycle }: {
    name: string; busy: boolean; lifecycle: LifecycleController;
}) {
    const [mode, setMode] = useState<"actions" | "delete">();
    const [confirmation, setConfirmation] = useState("");
    const close = () => { setMode(undefined); setConfirmation(""); };
    return <>
        <button type="button" disabled={busy} onClick={() => setMode("actions")}>More</button>
        {mode === "actions" && <Dialog key="actions" title={`Actions for ${name}`} close={close}>
            <div className="lifecycle-buttons">
                <button type="button" onClick={close}>Cancel</button>
                <button type="button" onClick={() => { close(); void lifecycle.run("Provision", name, name); }}>Re-run provisioning</button>
                <button type="button" className="lifecycle-danger" onClick={() => setMode("delete")}>Delete VM…</button>
            </div>
        </Dialog>}
        {mode === "delete" && <Dialog key="delete" title={`Delete ${name}?`} close={close}>
            <p>This permanently deletes the VM and its disks.</p>
            <form className="lifecycle-form" onSubmit={(event) => {
                event.preventDefault();
                if (confirmation !== name) return;
                close();
                void lifecycle.run("Delete", name, name, confirmation);
            }}>
                <label>Type {name} to confirm<input id="delete-vm-name" value={confirmation} autoFocus
                    onChange={(event) => setConfirmation(event.currentTarget.value)} /></label>
                <div className="lifecycle-buttons">
                    <button type="button" onClick={close}>Cancel</button>
                    <button className="lifecycle-danger" type="submit" disabled={confirmation !== name}>Delete VM</button>
                </div>
            </form>
        </Dialog>}
    </>;
}

const operationLabels = {
    Setup: [`Setting up ${thisHost}…`, "Host setup complete", "Host setup failed"],
    Create: ["Creating VM…", "VM created", "VM creation failed"],
    Provision: ["Provisioning VM…", "Provisioning complete", "Provisioning failed"],
    Delete: ["Deleting VM…", "VM deleted", "VM deletion failed"],
};

export function LifecycleStatus({ lifecycle }: { lifecycle: LifecycleController }) {
    const { host, job, run, dismiss } = lifecycle;
    const log = useRef<HTMLPreElement>(null);
    const lines = job?.progress?.lines;
    useEffect(() => {
        if (log.current) log.current.scrollTop = log.current.scrollHeight;
    }, [lines]);

    return <>
        {host?.error && <p className="notice header-notice" role="alert">{host.error}</p>}
        {host?.data === false && <div className="lifecycle-status">
            <p>Set up {thisHost} to create local VMs. Setup checks Lima and saves local-only port publishing.</p>
            <button type="button" disabled={job?.active} onClick={() => void run("Setup")}>Set up {thisHost}</button>
        </div>}
        {job && <section className="lifecycle-status" aria-label="VM operation progress">
            <div className="lifecycle-status-heading">
                <p id="lifecycle-result" role="status">{operationLabels[job.operation][job.active ? 0 : job.error ? 2 : 1]}
                    {job.name && ` · ${job.name}`}
                    {(job.active || job.error) && job.progress?.step && ` · ${job.progress.step}`}</p>
                {!job.active && <button type="button" onClick={dismiss}>Dismiss progress</button>}
            </div>
            {job.error && <p className="notice" role="alert">{job.error}</p>}
            {lines && lines.length > 0 && <pre id="lifecycle-log" aria-label="Operation log" tabIndex={0} ref={log}>{lines.join("\n")}</pre>}
            {!job.active && job.error && job.progress?.retry &&
                <button type="button" onClick={() => void run("Provision", job.name, job.name)}>Retry provisioning</button>}
        </section>}
    </>;
}
