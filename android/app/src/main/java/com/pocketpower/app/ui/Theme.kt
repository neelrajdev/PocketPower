package com.pocketpower.app.ui

import androidx.compose.foundation.Canvas
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke as StrokeStyle

// Dark palette shared by both screens.
val Bg = Color(0xFF0B0F14)
val Surface = Color(0xFF121922)
val SurfaceHigh = Color(0xFF1A2430)
val Stroke = Color(0xFF243040)
val TextMain = Color(0xFFE8EEF5)
val TextDim = Color(0xFF8A9AAE)
val Green = Color(0xFF34D399)
val Blue = Color(0xFF5B9DFF)
val Amber = Color(0xFFF5A524)
val Red = Color(0xFFF2555A)
val LightRed = Color(0xFFFF8A8F)

private val scheme = darkColorScheme(
    primary = Green,
    onPrimary = Color(0xFF04150E),
    secondary = Blue,
    onSecondary = Color(0xFF06122A),
    background = Bg,
    onBackground = TextMain,
    surface = Surface,
    onSurface = TextMain,
    surfaceVariant = SurfaceHigh,
    onSurfaceVariant = TextDim,
    outline = Stroke,
    error = Red,
    onError = Color(0xFF2A0507),
)

@Composable
fun PocketPowerTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = scheme, content = content)
}

enum class Glyph { SLEEP, RESTART, POWER }

/** Small vector icons drawn with Canvas, so no icon library is needed. */
@Composable
fun PowerGlyph(kind: Glyph, color: Color, modifier: Modifier = Modifier) {
    Canvas(modifier) {
        val w = size.width
        val h = size.height
        val pen = StrokeStyle(width = w * 0.11f, cap = StrokeCap.Round)
        when (kind) {
            Glyph.SLEEP -> {
                // Crescent moon.
                val moon = Path().apply {
                    moveTo(w * 0.66f, h * 0.10f)
                    cubicTo(w * 0.30f, h * 0.16f, w * 0.10f, h * 0.52f, w * 0.28f, h * 0.78f)
                    cubicTo(w * 0.46f, h * 1.02f, w * 0.86f, h * 0.96f, w * 0.94f, h * 0.62f)
                    cubicTo(w * 0.72f, h * 0.78f, w * 0.44f, h * 0.66f, w * 0.46f, h * 0.40f)
                    cubicTo(w * 0.48f, h * 0.24f, w * 0.66f, h * 0.10f, w * 0.66f, h * 0.10f)
                    close()
                }
                drawPath(moon, color)
            }
            Glyph.RESTART -> {
                drawArc(
                    color = color,
                    startAngle = -55f,
                    sweepAngle = 290f,
                    useCenter = false,
                    topLeft = Offset(w * 0.14f, h * 0.16f),
                    size = Size(w * 0.72f, h * 0.72f),
                    style = pen,
                )
                val arrow = Path().apply {
                    moveTo(w * 0.88f, h * 0.10f)
                    lineTo(w * 0.96f, h * 0.40f)
                    lineTo(w * 0.64f, h * 0.34f)
                    close()
                }
                drawPath(arrow, color)
            }
            Glyph.POWER -> {
                drawLine(
                    color = color,
                    start = Offset(w * 0.5f, h * 0.08f),
                    end = Offset(w * 0.5f, h * 0.46f),
                    strokeWidth = w * 0.11f,
                    cap = StrokeCap.Round,
                )
                drawArc(
                    color = color,
                    startAngle = -55f,
                    sweepAngle = 290f,
                    useCenter = false,
                    topLeft = Offset(w * 0.14f, h * 0.18f),
                    size = Size(w * 0.72f, h * 0.72f),
                    style = pen,
                )
            }
        }
    }
}
