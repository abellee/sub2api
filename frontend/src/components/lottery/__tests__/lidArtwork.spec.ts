import { expect, it, vi } from 'vitest'
import { paintLidArtwork } from '../airdrop/lidArtwork'

function context() {
  return { canvas: { width: 1024, height: 768 }, fillRect: vi.fn(), strokeRect: vi.fn(), fillText: vi.fn(), drawImage: vi.fn() } as unknown as CanvasRenderingContext2D
}
it('shows the TokenFree resource message when there is no uploaded image', () => {
  const ctx = context(); paintLidArtwork(ctx)
  expect(ctx.fillText).toHaveBeenCalledWith('空投资源由 TokenFree提供', expect.any(Number), expect.any(Number))
  expect(ctx.fillText).toHaveBeenCalledTimes(2)
  expect(ctx.drawImage).not.toHaveBeenCalled()
})
it('shows the whole uploaded image without drawing the default message over it', () => {
  const ctx = context(), image = { width: 600, height: 1200 } as HTMLImageElement
  paintLidArtwork(ctx, image)
  expect(ctx.drawImage).toHaveBeenCalledWith(image, 320, 0, 384, 768)
  expect(ctx.fillText).not.toHaveBeenCalled()
})
