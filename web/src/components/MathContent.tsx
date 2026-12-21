import { useMemo, type MouseEvent } from 'react';
import { renderSanitizedMathHTML } from '../lib/mathHtml';

interface MathContentProps {
  html: string;
  className?: string;
  onImageClick?: (src: string, alt: string) => void;
}

export function MathContent({ html, className, onImageClick }: MathContentProps) {
  const rendered = useMemo(() => renderSanitizedMathHTML(html), [html]);

  const handleClick = (e: MouseEvent<HTMLDivElement>) => {
    if (!onImageClick) return;
    const target = e.target as HTMLElement | null;
    if (target && target.tagName === 'IMG') {
      const img = target as HTMLImageElement;
      if (img.src) {
        e.stopPropagation();
        onImageClick(img.src, img.alt || 'Gambar soal');
      }
    }
  };

  return (
    <div
      className={className ? `rich-content ${className}` : 'rich-content'}
      onClick={handleClick}
      dangerouslySetInnerHTML={{ __html: rendered }}
    />
  );
}
