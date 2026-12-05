export function paintLidArtwork(ctx: CanvasRenderingContext2D, image?: HTMLImageElement) {
  const width = ctx.canvas.width, height = ctx.canvas.height
  ctx.fillStyle = '#333b28'; ctx.fillRect(0, 0, width, height)
  if (image) {
    const scale = Math.min(width / image.width, height / image.height)
    ctx.drawImage(image, (width - image.width * scale) / 2, (height - image.height * scale) / 2, image.width * scale, image.height * scale)
    return
  }
  ctx.strokeStyle = '#bfad77'; ctx.lineWidth = 4; ctx.strokeRect(48, 48, width - 96, height - 96)
  ctx.fillStyle = '#eee0ae'; ctx.textAlign = 'center'; ctx.textBaseline = 'middle'
  ctx.font = '48px "Microsoft YaHei", sans-serif'; ctx.fillText('空投资源由 TokenFree提供', width / 2, height * 0.43)
  ctx.fillStyle = '#c5c9ac'; ctx.font = '26px sans-serif'; ctx.fillText('TOKENFREE RESOURCE SUPPLY', width / 2, height * 0.62)
}
