import { notFound } from 'next/navigation';

// Any path under a locale that no page matches renders the locale's not-found page.
export default function CatchAll() {
  notFound();
}
