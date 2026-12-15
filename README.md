# BUSCAR

Buscador instantáneo de ficheros y carpetas para discos locales, unidades de red y servidores FTP,
pensado para decenas de millones de ficheros. Es un programa pequeño (un solo ejecutable, sin
instalación) que indexa en tu equipo y se usa desde el navegador en `http://127.0.0.1:7878`.

**Descarga e instrucciones: https://jamanteiga.github.io/BUSCAR/**

![Búsqueda en BUSCAR](site/captura-busqueda.png)

## Uso rápido (Windows)

1. Descarga [buscar-windows-amd64.zip](https://github.com/jamanteiga/BUSCAR/releases/latest/download/buscar-windows-amd64.zip) y descomprímelo.
2. Abre `BUSCAR.exe`. Si sale «Windows protegió su PC»: **Más información → Ejecutar de todas formas**.
3. En el navegador, elige **Unidad**, **Carpeta** o **Servidor FTP** y espera al primer índice.

## Funciones

- **Índice compacto**: unos 53 bytes por fichero (31 millones ≈ 1,6 GB de RAM). Indexado en paralelo,
  progreso en pantalla, se guarda en disco y se carga en menos de un segundo al arrancar.
  Reindexado automático cada 12 h (configurable por origen).
- **Orígenes**: unidades y carpetas locales, carpetas compartidas (`\\servidor\carpeta`) y FTP.
- **Búsqueda** por nombre mientras escribes, con comodines (`*.sldprt`), mayúsculas, palabra completa,
  ruta, regex y modificadores (`ext:dwg`, `size:>1mb`, `dm:hoy`, `cad:`…). 0,1 a 0,8 s con 31 millones.
- **Filtros**: Todo, Audio, Comprimido, Documento, Ejecutable, Carpeta, Imagen, Vídeo y **CAD**
  (`.IPT .IAM .DRW .DWG .DGN .SLDPRT .SLDASM .SLDDRW .IPJ`).
- **Menú contextual**: Abrir, Ejecutar, Abrir ubicación, Ver metadatos (solo lectura), copiar nombre y rutas.
- **Web**: rastrea una URL o IP hasta la profundidad indicada y busca en el texto de las páginas.
- **Arranque automático** con el equipo (opción en la ventana de orígenes) y botón **Cerrar BUSCAR**.

## Seguridad

Escucha solo en `127.0.0.1`. Comprueba la cabecera `Host` y exige una cabecera propia en las
peticiones que cambian algo; solo abre, ejecuta o lee metadatos dentro de los orígenes configurados.
Datos e índice en `%APPDATA%\buscar` (Windows), `~/Library/Application Support/buscar` (macOS) o
`~/.config/buscar` (Linux); registro en `buscar.log`.

## Desarrollo

```sh
go test ./...                 # pruebas del programa
./build.sh windows/amd64      # compila en dist/ (sin argumentos: todas las plataformas)
./package.sh                  # zip/tar.gz y SHA256SUMS en release/
npm test                      # pruebas de la versión web
BUSCAR_SCALE=30 go test ./internal/index -run Scale -v   # prueba con 30 millones de elementos
```

Cada cambio del programa que llega a `main` publica una versión nueva en
[Releases](https://github.com/jamanteiga/BUSCAR/releases) (versión base en `VERSION`).

## Versión web (alternativa ligera)

En [jamanteiga.github.io/BUSCAR/app/](https://jamanteiga.github.io/BUSCAR/app/) hay una versión que
funciona sin instalar nada (código en `site/app`), limitada por el navegador: hasta 2 millones de
elementos, sin ejecutar programas ni FTP.
