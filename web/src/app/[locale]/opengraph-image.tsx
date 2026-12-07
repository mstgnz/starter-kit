import { getTranslations } from 'next-intl/server';
import { ImageResponse } from 'next/og';
import { isLocale, routing } from '@/i18n/routing';

// The card shown when a page is shared, one per locale. It uses next/og's bundled Geist
// font, which covers every Turkish letter (checked 2026-12-06), so no font file ships.
const SIZE = { width: 1200, height: 630 };

// generateImageMetadata gives the card an alt text in the page's language; a plain alt
// export could hold one language only. An unknown first segment gets no image, so the route
// answers 404: a prefetch request skips proxy.ts, and without this guard every invented
// path would render a new image.
export async function generateImageMetadata({ params }: { params: { locale: string } }) {
  if (!isLocale(params.locale)) return [];
  const t = await getTranslations({ locale: params.locale, namespace: 'meta' });
  return [{ id: 'card', alt: `${t('siteName')}: ${t('tagline')}`, size: SIZE, contentType: 'image/png' }];
}

export default async function OpenGraphImage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  // Only reached for a known locale (generateImageMetadata); this narrows the type.
  const t = await getTranslations({ locale: isLocale(locale) ? locale : routing.defaultLocale, namespace: 'meta' });
  return new ImageResponse(
    (
      <div
        style={{
          display: 'flex',
          flexDirection: 'column',
          justifyContent: 'space-between',
          width: '100%',
          height: '100%',
          padding: 80,
          background: '#0f172a',
          color: '#ffffff',
        }}
      >
        <div style={{ fontSize: 40, opacity: 0.8 }}>{t('siteName')}</div>
        <div style={{ fontSize: 72, lineHeight: 1.15 }}>{t('tagline')}</div>
      </div>
    ),
    SIZE,
  );
}
