import { addCollection, Icon, type IconifyJSON } from '@iconify/react';
import type { CSSProperties } from 'react';
import data from './icons.generated.json';
import { cx } from './cx';

addCollection(data.solar as IconifyJSON);
addCollection(data.fluent as IconifyJSON);

export interface UIconProps {
  name: string;
  size?: number | string;
  className?: string;
  style?: CSSProperties;
  'aria-hidden'?: boolean | 'true' | 'false';
  'aria-label'?: string;
  'data-testid'?: string;
}

export function UIcon({ name, size = 16, className, style, ...rest }: UIconProps) {
  return <Icon icon={name} width={size} height={size} className={cx('inline-block shrink-0', className)} style={style} {...rest} />;
}

export function ColorIcon({ name, size = 20, desaturate = false, className }: { name: string; size?: number; desaturate?: boolean; className?: string }) {
  const icon = name.includes(':') ? name : `fluent-color:${name}`;
  return (
    <Icon
      icon={icon}
      width={size}
      height={size}
      aria-hidden
      className={cx('inline-block shrink-0', className)}
      style={desaturate ? { filter: 'saturate(0.6)' } : undefined}
    />
  );
}
