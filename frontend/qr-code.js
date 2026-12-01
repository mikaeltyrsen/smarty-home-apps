import QRCode from 'qrcode';
// Bundled locally: connection links are never sent to an external QR image service.
export function render(canvas, url) {
  return QRCode.toCanvas(canvas, url, {width:192,margin:4,errorCorrectionLevel:'M',color:{dark:'#151719',light:'#ffffff'}});
}
