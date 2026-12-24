import { DEFAULT_AVATAR } from '../../room/people'
import styles from './Avatar.module.css'

export function Avatar({ src, size = 40, alt = '' }: { src?: string; size?: number; alt?: string }) {
  return <img class={styles.avatar} src={src || DEFAULT_AVATAR} alt={alt} width={size} height={size}
    style={{ width: size, height: size }} />
}
