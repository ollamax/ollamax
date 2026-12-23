import { t } from "@/i18n";
import React from "react";

interface AppErrorBoundaryProps {
  children: React.ReactNode;
}

interface AppErrorBoundaryState {
  error: Error | null;
}

export class AppErrorBoundary extends React.Component<
  AppErrorBoundaryProps,
  AppErrorBoundaryState
> {
  state: AppErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): AppErrorBoundaryState {
    return { error };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo) {
    console.error("Unhandled UI error:", error, info.componentStack);
  }

  handleReset = () => {
    this.setState({ error: null });
  };

  render() {
    if (!this.state.error) {
      return this.props.children;
    }
    return (
      <ErrorFallback
        message={this.state.error.message}
        onReset={this.handleReset}
      />
    );
  }
}

export function ErrorFallback({
  message,
  onReset,
}: {
  message?: string;
  onReset: () => void;
}) {
  return (
    <div
      role="alert"
      className="flex h-screen w-screen flex-col items-center justify-center gap-4 bg-white p-8 text-center text-neutral-900 dark:bg-neutral-900 dark:text-neutral-100"
    >
      <h1 className="text-lg font-semibold">{t("界面遇到问题")}</h1>
      {message && (
        <p className="max-w-lg break-words text-sm text-neutral-600 dark:text-neutral-400">
          {message}
        </p>
      )}
      <button
        type="button"
        onClick={onReset}
        className="rounded-md border border-neutral-300 px-4 py-2 text-sm hover:bg-neutral-100 dark:border-neutral-700 dark:hover:bg-neutral-800"
      >
        {t("重试")}
      </button>
    </div>
  );
}
