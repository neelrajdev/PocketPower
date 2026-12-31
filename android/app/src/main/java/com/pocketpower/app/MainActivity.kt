package com.pocketpower.app

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import com.pocketpower.app.ui.PocketPowerApp
import com.pocketpower.app.ui.PocketPowerTheme

class MainActivity : ComponentActivity() {
    private val vm: AppViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            PocketPowerTheme {
                val state by vm.state.collectAsState()
                PocketPowerApp(state, vm)
            }
        }
    }
}
