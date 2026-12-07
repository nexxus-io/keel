import { useState, type FormEvent } from "react";
import { ArrowRight, LoaderCircle, ShieldCheck } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { toast } from "@/components/ui/toast";
import { Brand } from "@/components/brand";
import { ThemeButton } from "@/components/theme-button";
import { notify } from "@/components/notify";
import { session, type Account } from "@/auth/session";

export function Login({ message }: { message?: string }) {
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    try {
      await session.login(login, password);
      setPassword("");
    } catch (error) {
      notify(error);
    } finally {
      setBusy(false);
    }
  }
  return (
    <main className="min-h-screen bg-background px-5 py-7 sm:px-10">
      <header className="mx-auto flex max-w-6xl items-start justify-between">
        <Brand />
        <ThemeButton />
      </header>
      <div className="mx-auto grid min-h-[calc(100vh-8rem)] max-w-6xl items-center gap-10 py-12 lg:grid-cols-2">
        <section className="max-w-xl">
          <div className="mb-5 inline-flex items-center gap-2 rounded-full border bg-card px-3 py-1 text-xs text-muted-foreground">
            <ShieldCheck className="size-4 text-primary" />
            基础设施运维工作台
          </div>
          <h1 className="text-4xl font-semibold leading-tight tracking-tight sm:text-5xl">
            让基础设施
            <br />
            <span className="text-primary">清晰、有序地运转。</span>
          </h1>
          <p className="mt-6 max-w-md text-base leading-7 text-muted-foreground">
            集中管理资源与运维能力，为后续接入的业务模块提供统一入口。
          </p>
        </section>
        <section
          className="w-full max-w-md rounded-3xl border bg-card p-7 shadow-sm sm:ml-auto sm:p-9"
          aria-labelledby="login-title"
        >
          <div className="mb-8">
            <p className="mb-2 text-sm font-medium text-primary">欢迎回来</p>
            <h2 id="login-title" className="text-2xl font-semibold">
              登录工作台
            </h2>
            <p className="mt-2 text-sm text-muted-foreground">
              使用管理员分配的账号和密码登录。
            </p>
          </div>
          {message && (
            <p
              role="status"
              className="mb-5 rounded-xl border bg-muted px-4 py-3 text-sm"
            >
              {message}
            </p>
          )}
          <form onSubmit={submit} className="space-y-5">
            <div className="space-y-2">
              <Label htmlFor="login" required>
                账号
              </Label>
              <Input
                id="login"
                name="username"
                autoComplete="username"
                required
                value={login}
                onChange={(e) => setLogin(e.target.value)}
                className="h-11"
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="password" required>
                密码
              </Label>
              <Input
                id="password"
                name="password"
                type="password"
                autoComplete="current-password"
                required
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="h-11"
              />
            </div>
            <Button type="submit" disabled={busy} className="h-11 w-full">
              {busy ? (
                <>
                  <LoaderCircle className="animate-spin" />
                  正在登录
                </>
              ) : (
                <>
                  登录
                  <ArrowRight />
                </>
              )}
            </Button>
          </form>
          <p className="mt-6 text-xs leading-5 text-muted-foreground">
            首次登录后，请按提示修改初始密码。
          </p>
        </section>
      </div>
    </main>
  );
}

export function ChangePassword({ account }: { account: Account }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    if (next !== confirm) {
      toast.add({ type: "error", title: "两次输入的新密码不一致。" });
      return;
    }
    const bytes = new TextEncoder().encode(next).length;
    if (bytes < 10 || bytes > 72) {
      toast.add({ type: "error", title: "新密码需要为 10 至 72 字节。" });
      return;
    }
    setBusy(true);
    try {
      await session.changePassword(current, next);
    } catch (error) {
      notify(error);
    } finally {
      setBusy(false);
    }
  }
  return (
    <main className="min-h-screen bg-background px-5 py-7 sm:px-10">
      <header className="mx-auto flex max-w-6xl justify-between">
        <Brand />
        <ThemeButton />
      </header>
      <section className="mx-auto mt-16 w-full max-w-md rounded-3xl border bg-card p-7 shadow-sm sm:p-9">
        <p className="text-sm font-medium text-primary">账号安全</p>
        <h1 className="mt-2 text-2xl font-semibold">修改初始密码</h1>
        <p className="mt-3 text-sm leading-6 text-muted-foreground">
          {account.login}，首次登录需要先修改密码。完成后请使用新密码重新登录。
        </p>
        <form onSubmit={submit} className="mt-7 space-y-5">
          <div className="space-y-2">
            <Label htmlFor="current-password" required>
              当前密码
            </Label>
            <Input
              id="current-password"
              type="password"
              autoComplete="current-password"
              required
              value={current}
              onChange={(e) => setCurrent(e.target.value)}
              className="h-11"
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="new-password" required>
              新密码
            </Label>
            <Input
              id="new-password"
              type="password"
              autoComplete="new-password"
              required
              value={next}
              onChange={(e) => setNext(e.target.value)}
              className="h-11"
            />
            <p className="text-xs text-muted-foreground">
              长度为 10 至 72 字节。
            </p>
          </div>
          <div className="space-y-2">
            <Label htmlFor="confirm-password" required>
              确认新密码
            </Label>
            <Input
              id="confirm-password"
              type="password"
              autoComplete="new-password"
              required
              value={confirm}
              onChange={(e) => setConfirm(e.target.value)}
              className="h-11"
            />
          </div>
          <Button type="submit" disabled={busy} className="h-11 w-full">
            {busy ? "正在保存" : "保存并重新登录"}
          </Button>
        </form>
        <Button
          variant="ghost"
          className="mt-4 w-full"
          onClick={() => void session.logout().catch(notify)}
        >
          退出登录
        </Button>
      </section>
    </main>
  );
}
