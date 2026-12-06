// The signed-out pages: one narrow column in the middle of the screen.
export default function AuthLayout({ children }: LayoutProps<'/[locale]'>) {
  return (
    <main className="flex min-h-dvh items-center justify-center p-6">
      <div className="w-full max-w-sm space-y-4">{children}</div>
    </main>
  );
}
