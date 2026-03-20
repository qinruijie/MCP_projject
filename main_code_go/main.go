package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

// ========== 数据结构 ==========

type ToolRequest struct {
	Tool   string                 `json:"tool" binding:"required"`
	Args   map[string]interface{} `json:"args" binding:"required"`
	Stream bool                   `json:"stream"`
}

type Tool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"`
}

// ========== 全局变量 ==========

var tools = []Tool{
	{
		Name:        "hello",
		Description: "Say hello to someone",
		Parameters: map[string]interface{}{
			"name": map[string]interface{}{
				"type":        "string",
				"description": "Your name",
				"example":     "Zhang San",
			},
		},
	},
	{
		Name:        "weather",
		Description: "Get real-time weather",
		Parameters: map[string]interface{}{
			"city": map[string]interface{}{
				"type":        "string",
				"description": "City name",
				"example":     "Beijing",
			},
		},
	},
	{
		Name:        "tsp",
		Description: "Traveling Salesman Problem solver",
		Parameters: map[string]interface{}{
			"cities": map[string]interface{}{
				"type":        "array",
				"description": "List of cities",
				"example":     []string{"Beijing", "Shanghai", "Guangzhou", "Shenzhen"},
			},
			"algorithm": map[string]interface{}{
				"type":        "string",
				"description": "Algorithm: greedy/dp/approx",
				"example":     "greedy",
			},
		},
	},
	{
		Name:        "calculator",
		Description: "Simple calculator",
		Parameters: map[string]interface{}{
			"expression": map[string]interface{}{
				"type":        "string",
				"description": "Math expression",
				"example":     "10 + 20 * 3",
			},
		},
	},
	{
		Name:        "fibonacci",
		Description: "Calculate Fibonacci sequence",
		Parameters: map[string]interface{}{
			"n": map[string]interface{}{
				"type":        "number",
				"description": "Sequence length",
				"example":     10,
			},
		},
	},
	{
		Name:        "prime",
		Description: "Check if number is prime",
		Parameters: map[string]interface{}{
			"number": map[string]interface{}{
				"type":        "number",
				"description": "Number to check",
				"example":     17,
			},
		},
	},
}

// 天气缓存 - 添加互斥锁保证并发安全
type WeatherCache struct {
	Data   map[string]CachedWeather
	Expiry int64
	mu     sync.RWMutex // 读写锁
}

type CachedWeather struct {
	Data      map[string]interface{}
	Timestamp int64
}

var weatherCache = WeatherCache{
	Data:   make(map[string]CachedWeather),
	Expiry: 1800, // 30 minutes
}

// ========== 工具函数 ==========

// ---------- 天气（并发安全版）----------
func getWeather(city string) map[string]interface{} {
	// 1. 先尝试从缓存读取（加读锁）
	weatherCache.mu.RLock()
	if cached, ok := weatherCache.Data[city]; ok {
		if time.Now().Unix()-cached.Timestamp < weatherCache.Expiry {
			result := make(map[string]interface{})
			// 复制数据，避免外部修改影响缓存
			for k, v := range cached.Data {
				result[k] = v
			}
			result["from_cache"] = true
			weatherCache.mu.RUnlock()
			return result
		}
	}
	weatherCache.mu.RUnlock()

	// 2. 调用API获取新数据
	result := fetchWeatherFromAPI(city)

	// 3. 存入缓存（加写锁）
	weatherCache.mu.Lock()
	weatherCache.Data[city] = CachedWeather{
		Data:      result,
		Timestamp: time.Now().Unix(),
	}
	weatherCache.mu.Unlock()

	return result
}

// 分离API调用逻辑
func fetchWeatherFromAPI(city string) map[string]interface{} {
	client := &http.Client{Timeout: 10 * time.Second}
	encodedCity := strings.ReplaceAll(city, " ", "%20")
	url := fmt.Sprintf("https://wttr.in/%s?format=j1", encodedCity)

	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0")

	resp, err := client.Do(req)
	if err != nil {
		// API失败，返回模拟数据
		weatherTypes := []string{"Sunny", "Cloudy", "Rainy", "Stormy"}
		rand.Seed(time.Now().UnixNano())

		return map[string]interface{}{
			"city":        city,
			"temperature": fmt.Sprintf("%d°C", rand.Intn(15)+15),
			"weather":     weatherTypes[rand.Intn(len(weatherTypes))],
			"humidity":    fmt.Sprintf("%d%%", rand.Intn(40)+40),
			"windspeed":   fmt.Sprintf("%d km/h", rand.Intn(15)+5),
			"feels_like":  fmt.Sprintf("%d°C", rand.Intn(15)+15),
			"update_time": time.Now().Format("2006-01-02 15:04:05"),
			"source":      "Simulated data",
			"from_cache":  false,
		}
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var data map[string]interface{}
	json.Unmarshal(body, &data)

	if data["current_condition"] == nil {
		return map[string]interface{}{
			"city":        city,
			"temperature": "N/A",
			"weather":     "Unknown",
			"source":      "API Error",
		}
	}

	currentCondition := data["current_condition"].([]interface{})[0].(map[string]interface{})
	var areaName string
	if data["nearest_area"] != nil {
		nearestArea := data["nearest_area"].([]interface{})[0].(map[string]interface{})
		areaName = nearestArea["areaName"].([]interface{})[0].(map[string]interface{})["value"].(string)
	} else {
		areaName = city
	}

	return map[string]interface{}{
		"city":        areaName,
		"temperature": currentCondition["temp_C"].(string) + "°C",
		"weather":     currentCondition["weatherDesc"].([]interface{})[0].(map[string]interface{})["value"],
		"humidity":    currentCondition["humidity"].(string) + "%",
		"windspeed":   currentCondition["windspeedKmph"].(string) + " km/h",
		"feels_like":  currentCondition["FeelsLikeC"].(string) + "°C",
		"update_time": currentCondition["localObsDateTime"],
		"source":      "wttr.in",
		"from_cache":  false,
	}
}

// ---------- TSP ----------
func calculateDistance(city1, city2 string) float64 {
	hash := int64(0)
	for _, c := range city1 + city2 {
		hash += int64(c)
	}
	return 100 + float64(hash%900)
}

func solveTSPGreedy(cities []string) map[string]interface{} {
	if len(cities) <= 1 {
		return map[string]interface{}{
			"path":             cities,
			"total_distance":   0,
			"algorithm":        "greedy",
			"path_description": strings.Join(cities, " -> "),
		}
	}

	unvisited := make([]string, len(cities)-1)
	copy(unvisited, cities[1:])
	current := cities[0]
	path := []string{current}
	totalDistance := 0.0

	for len(unvisited) > 0 {
		nearestIdx := 0
		minDist := math.MaxFloat64
		for i, city := range unvisited {
			dist := calculateDistance(current, city)
			if dist < minDist {
				minDist = dist
				nearestIdx = i
			}
		}

		totalDistance += minDist
		current = unvisited[nearestIdx]
		path = append(path, current)
		unvisited = append(unvisited[:nearestIdx], unvisited[nearestIdx+1:]...)
	}

	totalDistance += calculateDistance(path[len(path)-1], path[0])
	path = append(path, path[0])

	return map[string]interface{}{
		"path":             path,
		"total_distance":   math.Round(totalDistance*100) / 100,
		"algorithm":        "greedy",
		"path_description": strings.Join(path, " -> "),
	}
}

func solveTSP(cities []string, algorithm string) map[string]interface{} {
	if len(cities) <= 1 {
		return map[string]interface{}{
			"path":             cities,
			"total_distance":   0,
			"algorithm":        algorithm,
			"path_description": strings.Join(cities, " -> "),
			"note":             "Not enough cities",
		}
	}

	var result map[string]interface{}
	switch algorithm {
	case "greedy":
		result = solveTSPGreedy(cities)
	case "dp", "approx":
		result = solveTSPGreedy(cities)
		result["algorithm"] = algorithm
		result["note"] = "Using simplified algorithm"
	default:
		result = solveTSPGreedy(cities)
	}

	result["num_cities"] = len(cities)
	return result
}

// ---------- 计算器 ----------
func safeEval(expression string) map[string]interface{} {
	expr := strings.ReplaceAll(expression, " ", "")

	for _, c := range expr {
		if !unicode.IsDigit(c) && c != '+' && c != '-' && c != '*' && c != '/' && c != '(' && c != ')' && c != '.' {
			return map[string]interface{}{
				"error":      "Invalid characters in expression",
				"expression": expression,
			}
		}
	}

	result := 0.0
	if strings.Contains(expr, "+") {
		parts := strings.Split(expr, "+")
		for _, p := range parts {
			val, _ := strconv.ParseFloat(p, 64)
			result += val
		}
	} else if strings.Contains(expr, "-") {
		parts := strings.Split(expr, "-")
		result, _ = strconv.ParseFloat(parts[0], 64)
		for i := 1; i < len(parts); i++ {
			val, _ := strconv.ParseFloat(parts[i], 64)
			result -= val
		}
	} else if strings.Contains(expr, "*") {
		result = 1.0
		parts := strings.Split(expr, "*")
		for _, p := range parts {
			val, _ := strconv.ParseFloat(p, 64)
			result *= val
		}
	} else if strings.Contains(expr, "/") {
		parts := strings.Split(expr, "/")
		result, _ = strconv.ParseFloat(parts[0], 64)
		for i := 1; i < len(parts); i++ {
			val, _ := strconv.ParseFloat(parts[i], 64)
			if val == 0 {
				return map[string]interface{}{
					"error":      "Division by zero",
					"expression": expression,
				}
			}
			result /= val
		}
	} else {
		result, _ = strconv.ParseFloat(expr, 64)
	}

	return map[string]interface{}{
		"result":     result,
		"expression": expression,
		"formatted":  fmt.Sprintf("%s = %v", expression, result),
	}
}

// ---------- 斐波那契 ----------
func fibonacci(n int) map[string]interface{} {
	if n <= 0 {
		return map[string]interface{}{"error": "n must be greater than 0"}
	}
	if n > 100 {
		return map[string]interface{}{"error": "n is too large, please use n < 100"}
	}

	fib := []int64{0, 1}
	for i := 2; i < n; i++ {
		fib = append(fib, fib[i-1]+fib[i-2])
	}

	return map[string]interface{}{
		"sequence": fib[:n],
		"length":   n,
		"last":     fib[n-1],
	}
}

// ---------- 素数 ----------
func isPrime(n int) map[string]interface{} {
	if n <= 1 {
		return map[string]interface{}{
			"number":   n,
			"is_prime": false,
			"reason":   "Numbers <= 1 are not prime",
		}
	}
	if n <= 3 {
		return map[string]interface{}{
			"number":   n,
			"is_prime": true,
		}
	}
	if n%2 == 0 {
		return map[string]interface{}{
			"number":       n,
			"is_prime":     false,
			"divisible_by": 2,
		}
	}
	if n%3 == 0 {
		return map[string]interface{}{
			"number":       n,
			"is_prime":     false,
			"divisible_by": 3,
		}
	}

	for i := 5; i*i <= n; i += 6 {
		if n%i == 0 {
			return map[string]interface{}{
				"number":       n,
				"is_prime":     false,
				"divisible_by": i,
			}
		}
		if n%(i+2) == 0 {
			return map[string]interface{}{
				"number":       n,
				"is_prime":     false,
				"divisible_by": i + 2,
			}
		}
	}

	return map[string]interface{}{
		"number":   n,
		"is_prime": true,
	}
}

// ========== HTTP处理函数 ==========

func rootHandler(c *gin.Context) {
	c.JSON(200, gin.H{
		"message": "MCP Server - Go Version (并发安全版)",
		"version": "1.1.0",
		"features": []string{
			"Weather query",
			"TSP solver",
			"Calculator",
			"Fibonacci",
			"Prime check",
			"Hello",
			"Streaming response",
			"Concurrency safe",
		},
		"endpoints": gin.H{
			"/":          "Home",
			"/health":    "Health check",
			"/tools":     "Tools list",
			"/call_tool": "Call tool",
			"/test":      "Test page",
		},
	})
}

func healthHandler(c *gin.Context) {
	weatherCache.mu.RLock()
	cacheSize := len(weatherCache.Data)
	weatherCache.mu.RUnlock()

	c.JSON(200, gin.H{
		"status":      "ok",
		"version":     "1.1.0",
		"cache_size":  cacheSize,
		"tools_count": len(tools),
		"timestamp":   time.Now().Format(time.RFC3339),
	})
}

func toolsHandler(c *gin.Context) {
	c.JSON(200, gin.H{
		"tools": tools,
		"count": len(tools),
	})
}

func callToolHandler(c *gin.Context) {
	var req ToolRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	// 流式返回
	if req.Stream {
		c.Writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
		c.Writer.Header().Set("Cache-Control", "no-cache")
		c.Writer.WriteHeader(http.StatusOK)

		flusher, ok := c.Writer.(http.Flusher)
		if !ok {
			c.String(http.StatusInternalServerError, "Streaming unsupported")
			return
		}

		streamToolResponse(c, flusher, req.Tool, req.Args)
		return
	}

	// 非流式返回
	var result map[string]interface{}

	switch req.Tool {
	case "hello":
		name, _ := req.Args["name"].(string)
		if name == "" {
			name = "world"
		}
		result = map[string]interface{}{
			"result": fmt.Sprintf("Hello, %s!", name),
			"tool":   "hello",
		}

	case "weather":
		city, _ := req.Args["city"].(string)
		if city == "" {
			city = "Beijing"
		}
		weatherResult := getWeather(city)
		result = map[string]interface{}{
			"result": weatherResult,
			"tool":   "weather",
		}

	case "tsp":
		citiesInterface, _ := req.Args["cities"].([]interface{})
		cities := make([]string, len(citiesInterface))
		for i, v := range citiesInterface {
			cities[i] = v.(string)
		}
		algorithm, _ := req.Args["algorithm"].(string)
		if algorithm == "" {
			algorithm = "greedy"
		}
		tspResult := solveTSP(cities, algorithm)
		result = map[string]interface{}{
			"result": tspResult,
			"tool":   "tsp",
		}

	case "calculator":
		expression, _ := req.Args["expression"].(string)
		if expression == "" {
			expression = "10 + 20"
		}
		calcResult := safeEval(expression)
		result = map[string]interface{}{
			"result": calcResult,
			"tool":   "calculator",
		}

	case "fibonacci":
		nFloat, _ := req.Args["n"].(float64)
		n := int(nFloat)
		if n == 0 {
			n = 10
		}
		fibResult := fibonacci(n)
		result = map[string]interface{}{
			"result": fibResult,
			"tool":   "fibonacci",
		}

	case "prime":
		numFloat, _ := req.Args["number"].(float64)
		num := int(numFloat)
		if num == 0 {
			num = 17
		}
		primeResult := isPrime(num)
		result = map[string]interface{}{
			"result": primeResult,
			"tool":   "prime",
		}

	default:
		c.JSON(400, gin.H{"error": fmt.Sprintf("Unknown tool: %s", req.Tool)})
		return
	}

	c.JSON(200, result)
}

// 流式响应处理
func streamToolResponse(c *gin.Context, flusher http.Flusher, tool string, args map[string]interface{}) {
	switch tool {
	case "hello":
		name, _ := args["name"].(string)
		if name == "" {
			name = "world"
		}
		c.Writer.Write([]byte("👋 "))
		flusher.Flush()
		time.Sleep(200 * time.Millisecond)
		c.Writer.Write([]byte("Hello"))
		flusher.Flush()
		time.Sleep(200 * time.Millisecond)
		c.Writer.Write([]byte(fmt.Sprintf(", %s", name)))
		flusher.Flush()
		time.Sleep(200 * time.Millisecond)
		c.Writer.Write([]byte("!"))
		flusher.Flush()

	case "weather":
		city, _ := args["city"].(string)
		if city == "" {
			city = "Beijing"
		}
		c.Writer.Write([]byte(fmt.Sprintf("🔍 Querying weather for %s...\n", city)))
		flusher.Flush()
		time.Sleep(300 * time.Millisecond)

		result := getWeather(city)

		c.Writer.Write([]byte(fmt.Sprintf("📍 City: %v\n", result["city"])))
		flusher.Flush()
		time.Sleep(100 * time.Millisecond)
		c.Writer.Write([]byte(fmt.Sprintf("🌡️ Temperature: %v\n", result["temperature"])))
		flusher.Flush()
		time.Sleep(100 * time.Millisecond)
		c.Writer.Write([]byte(fmt.Sprintf("☀️ Weather: %v\n", result["weather"])))
		flusher.Flush()

	default:
		c.Writer.Write([]byte("Unknown tool"))
		flusher.Flush()
	}
}

// ========== 主函数 ==========

func main() {
	// 设置Gin模式
	gin.SetMode(gin.ReleaseMode)

	// 创建路由
	r := gin.New()        // 使用New而不是Default，避免默认的recovery中间件
	r.Use(gin.Recovery()) // 添加recovery中间件
	r.Use(gin.Logger())   // 添加日志中间件

	// 配置CORS
	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"*"},
		AllowMethods:     []string{"GET", "POST", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))

	// 路由配置
	r.GET("/", rootHandler)
	r.GET("/health", healthHandler)
	r.GET("/tools", toolsHandler)
	r.POST("/call_tool", callToolHandler)
	r.GET("/weather/:city", func(c *gin.Context) {
		city := c.Param("city")
		result := getWeather(city)
		c.JSON(200, gin.H{"result": result})
	})
	r.GET("/fibonacci/:n", func(c *gin.Context) {
		nStr := c.Param("n")
		n, err := strconv.Atoi(nStr)
		if err != nil || n > 100 {
			c.JSON(400, gin.H{"error": "Invalid parameter"})
			return
		}
		result := fibonacci(n)
		c.JSON(200, gin.H{"result": result})
	})
	r.GET("/prime/:number", func(c *gin.Context) {
		numStr := c.Param("number")
		num, err := strconv.Atoi(numStr)
		if err != nil {
			c.JSON(400, gin.H{"error": "Invalid parameter"})
			return
		}
		result := isPrime(num)
		c.JSON(200, gin.H{"result": result})
	})
	r.GET("/test", func(c *gin.Context) {
		// 简单的HTML测试页面
		html := `<!DOCTYPE html>
<html>
<head><title>MCP Test</title></head>
<body><h1>MCP Server Running</h1><p>并发安全版 v1.1.0</p></body>
</html>`
		c.Header("Content-Type", "text/html")
		c.String(200, html)
	})

	// 启动服务器
	fmt.Println("🚀 MCP Server (Go并发安全版) running on http://localhost:8080")
	r.Run(":8080")
}
