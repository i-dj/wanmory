// squareImage 取图片正中的正方形，缩到 256 像素，返回 data:image/…（YesNAS 的头像就是这么存的）
export async function squareImage(url: string): Promise<string> {
  const res = await fetch(url)
  if (!res.ok) throw new Error(String(res.status))
  const image = await createImageBitmap(await res.blob())
  const side = Math.min(image.width, image.height)
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = 256
  const ctx = canvas.getContext('2d')!
  ctx.imageSmoothingQuality = 'high'
  ctx.drawImage(image, (image.width - side) / 2, (image.height - side) / 2, side, side, 0, 0, 256, 256)
  image.close()
  return canvas.toDataURL('image/jpeg', 0.88)
}
