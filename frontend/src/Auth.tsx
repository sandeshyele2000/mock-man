import {
  createContext,
  useContext,
  useEffect,
  useState,
  type ReactNode,
} from "react";
import { useQueryClient } from "@tanstack/react-query";
import { api, ApiError } from "./api";
import { MockmanMark } from "./components/brand";
import { Button } from "./components/ui/button";
import { useTheme } from "./hooks/useTheme";

export type User = { id: string; email: string };
type AuthState = { user: User; logout: () => Promise<void> };
const AuthContext = createContext<AuthState | null>(null);
export const useAuth = () => useContext(AuthContext);
export const SESSION_KEY = "mockman.session";

export function Auth({ children }: { children: ReactNode }) {
  const client = useQueryClient();
  const { theme } = useTheme();
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState(true);
  const [mode, setMode] = useState<"login" | "register">("login");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    let active = true;
    if (!localStorage.getItem(SESSION_KEY)) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError("");
    api<User>("/api/auth/me")
      .then((value) => {
        if (active) setUser(value);
      })
      .catch((cause: unknown) => {
        if (!active) return;
        if (cause instanceof ApiError && cause.status === 401)
          localStorage.removeItem(SESSION_KEY);
        else
          setError(
            cause instanceof Error
              ? cause.message
              : "Could not connect to Mockman.",
          );
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [retry]);
  useEffect(() => {
    function sessionChanged(event: StorageEvent) {
      if (event.key === SESSION_KEY) {
        client.clear();
        setUser(null);
        setRetry((value) => value + 1);
      }
    }
    function revoked() {
      localStorage.removeItem(SESSION_KEY);
      client.clear();
      setUser(null);
      setPassword("");
    }
    window.addEventListener("storage", sessionChanged);
    window.addEventListener("mockman:unauthorized", revoked);
    return () => {
      window.removeEventListener("storage", sessionChanged);
      window.removeEventListener("mockman:unauthorized", revoked);
    };
  }, [client]);
  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError("");
    try {
      const result = await api<{ user: User; token: string }>(
        `/api/auth/${mode}`,
        "POST",
        { email, password },
      );
      localStorage.setItem(SESSION_KEY, result.token);
      client.clear();
      setPassword("");
      setUser(result.user);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not sign in.");
    } finally {
      setBusy(false);
    }
  }
  async function logout() {
    await api("/api/auth/logout", "POST", {});
    localStorage.removeItem(SESSION_KEY);
    client.clear();
    setPassword("");
    setUser(null);
    setMode("login");
  }
  if (loading)
    return (
      <div className="boot" data-theme={theme}>
        <MockmanMark size={32} />
        <h2>Opening Mockman…</h2>
      </div>
    );
  if (user)
    return <AuthContext value={{ user, logout }}>{children}</AuthContext>;
  const storedSession = !!localStorage.getItem(SESSION_KEY);
  return (
    <main className="auth-page" data-theme={theme}>
      <section className="auth-card" aria-labelledby="auth-title">
        <div className="auth-brand">
          <MockmanMark size={36} />
          <span>Mockman</span>
        </div>
        <h1 id="auth-title">
          {mode === "login" ? "Welcome back" : "Create your account"}
        </h1>
        <p>
          {mode === "login"
            ? "Log in to your workspace and projects."
            : "Your workspace, ready for all your projects."}
        </p>
        {error && (
          <p role="alert" className="auth-error">
            {error}
          </p>
        )}
        {storedSession ? (
          <Button onClick={() => setRetry((value) => value + 1)}>
            Retry connection
          </Button>
        ) : (
          <>
            <form onSubmit={(event) => void submit(event)}>
              <label htmlFor="auth-email">Email</label>
              <input
                id="auth-email"
                type="email"
                autoComplete="email"
                required
                maxLength={254}
                value={email}
                onChange={(event) => setEmail(event.target.value)}
                disabled={busy}
              />
              <label htmlFor="auth-password">Password</label>
              <input
                id="auth-password"
                type="password"
                autoComplete={
                  mode === "login" ? "current-password" : "new-password"
                }
                required
                minLength={mode === "register" ? 12 : undefined}
                maxLength={1024}
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                disabled={busy}
                aria-describedby={
                  mode === "register" ? "password-help" : undefined
                }
              />
              {mode === "register" && (
                <small id="password-help">Use at least 12 characters.</small>
              )}
              <Button type="submit" disabled={busy}>
                {busy
                  ? "Please wait…"
                  : mode === "login"
                    ? "Log in"
                    : "Sign up"}
              </Button>
            </form>
            <div className="auth-switch">
              {mode === "login"
                ? "New to Mockman?"
                : "Already have an account?"}{" "}
              <Button
                variant="ghost"
                disabled={busy}
                onClick={() => {
                  setMode(mode === "login" ? "register" : "login");
                  setPassword("");
                  setError("");
                }}
              >
                {mode === "login" ? "Sign up" : "Log in"}
              </Button>
            </div>
            <small>You stay logged in until you log out.</small>
          </>
        )}
      </section>
    </main>
  );
}
